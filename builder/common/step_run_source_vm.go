package common

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"os"
	"reflect"

	oscgo "github.com/outscale/osc-sdk-go/services/osc/v3"

	"github.com/hashicorp/packer-plugin-sdk/communicator"
	"github.com/hashicorp/packer-plugin-sdk/multistep"
	packersdk "github.com/hashicorp/packer-plugin-sdk/packer"
	"github.com/hashicorp/packer-plugin-sdk/template/interpolate"
	"github.com/outscale/goutils/sdk/ptr"
	"github.com/outscale/packer-plugin-outscale/builder/common/retry"
)

const (
	RunSourceVmBSUExpectedRootDevice = "bsu"
)

type StepRunSourceVm struct {
	BlockDevices                BlockDevices
	Comm                        *communicator.Config
	Ctx                         interpolate.Context
	Debug                       bool
	BsuOptimized                bool
	EnableT2Unlimited           bool
	ExpectedRootDevice          string
	IamVmProfile                string
	VmInitiatedShutdownBehavior string
	VmType                      string
	IsRestricted                bool
	SourceOMI                   string
	Tags                        TagMap
	UserData                    string
	UserDataFile                string
	VolumeTags                  TagMap
	RawRegion                   string
	BootMode                    oscgo.BootMode
	vmId                        string
}

func (s *StepRunSourceVm) Run(ctx context.Context, state multistep.StateBag) multistep.StepAction {
	oscconn := state.Get("osc").(*Client)
	securityGroupIds := state.Get("securityGroupIds").([]string)
	ui := state.Get("ui").(packersdk.Ui)

	userData := s.UserData
	if s.UserDataFile != "" {
		contents, err := os.ReadFile(s.UserDataFile)
		if err != nil {
			state.Put("error", fmt.Errorf("problem reading user data file: %w", err))
			return multistep.ActionHalt
		}

		userData = string(contents)
	}

	// Test if it is encoded already, and if not, encode it
	if _, err := base64.StdEncoding.DecodeString(userData); err != nil {
		log.Printf("[DEBUG] base64 encoding user data...")
		userData = base64.StdEncoding.EncodeToString([]byte(userData))
	}

	ui.Say("Launching a source OUTSCALE vm...")
	image, ok := state.Get("source_image").(oscgo.Image)
	if !ok {
		state.Put("error", errors.New("source_image type assertion failed"))
		return multistep.ActionHalt
	}
	s.SourceOMI = image.ImageId

	if s.ExpectedRootDevice != "" && image.RootDeviceType != s.ExpectedRootDevice {
		state.Put("error", fmt.Errorf(
			"the provided source OMI has an invalid root device type.\n"+
				"Expected '%s', got '%s'",
			s.ExpectedRootDevice, image.RootDeviceType,
		))
		return multistep.ActionHalt
	}

	var vmId string

	ui.Say("Adding tags to source vm")
	if _, exists := s.Tags["Name"]; !exists {
		s.Tags["Name"] = "Packer Builder"
	}

	rawRegion := s.RawRegion

	oscTags, err := s.Tags.OSCTags(s.Ctx, rawRegion, state)
	if err != nil {
		err := fmt.Errorf("error tagging source vm: %w", err)
		state.Put("error", err)
		ui.Error(err.Error())
		return multistep.ActionHalt
	}

	volTags, err := s.VolumeTags.OSCTags(s.Ctx, rawRegion, state)
	if err != nil {
		err := fmt.Errorf("error tagging volumes: %w", err)
		state.Put("error", err)
		ui.Error(err.Error())
		return multistep.ActionHalt
	}

	blockDevice := s.BlockDevices.BuildOSCLaunchDevices()
	vmcount := int(1)
	subregion := state.Get("subregion_name").(string)
	subnetID := state.Get("subnet_id").(string)

	runOpts := oscgo.CreateVmsRequest{
		ImageId:             s.SourceOMI,
		VmType:              &s.VmType,
		UserData:            &userData,
		MaxVmsCount:         &vmcount,
		MinVmsCount:         &vmcount,
		BsuOptimized:        &s.BsuOptimized,
		BlockDeviceMappings: blockDevice,
	}
	if s.BootMode != "" {
		runOpts.BootMode = &s.BootMode
	}
	log.Printf("subregion is %s", subregion)
	if subregion != "" {
		runOpts.Placement = &oscgo.Placement{SubregionName: subregion}
	}

	if s.Comm.SSHKeyPairName != "" {
		runOpts.KeypairName = &s.Comm.SSHKeyPairName
	}

	runOpts.SubnetId = &subnetID
	runOpts.SecurityGroupIds = securityGroupIds

	if s.ExpectedRootDevice == "bsu" {
		runOpts.VmInitiatedShutdownBehavior = &s.VmInitiatedShutdownBehavior
	}

	runResp, err := oscconn.CreateVms(ctx, runOpts)
	if err != nil {
		err := fmt.Errorf("error launching source vm: %w", err)
		state.Put("error", err)
		ui.Error(err.Error())
		return multistep.ActionHalt
	}
	vmId = (*runResp.Vms)[0].VmId
	volumeId := (*runResp.Vms)[0].BlockDeviceMappings[0].Bsu.VolumeId

	// Set the vm ID so that the cleanup works properly
	s.vmId = vmId

	ui.Say("Vm ID: " + vmId)
	ui.Say(fmt.Sprintf("Waiting for vm (%v) to become ready...", vmId))

	request := oscgo.ReadVmsRequest{
		Filters: &oscgo.FiltersVm{
			VmIds: &[]string{vmId},
		},
	}
	if err := WaitUntilForOscVmRunning(ctx, oscconn, vmId); err != nil {
		err := fmt.Errorf("error waiting for vm (%s) to become ready: %w", vmId, err)
		state.Put("error", err)
		ui.Error(err.Error())
		return multistep.ActionHalt
	}

	// Set Vm tags and vollume tags
	if len(oscTags) > 0 {
		if err := CreateOSCTags(ctx, oscconn, s.vmId, ui, oscTags); err != nil {
			err := fmt.Errorf("error creating tags for vm (%s): %w", s.vmId, err)
			state.Put("error", err)
			ui.Error(err.Error())
			return multistep.ActionHalt
		}
	}

	if len(volTags) > 0 {
		if err := CreateOSCTags(ctx, oscconn, volumeId, ui, volTags); err != nil {
			err := fmt.Errorf("error creating tags for volume (%s): %w", volumeId, err)
			state.Put("error", err)
			ui.Error(err.Error())
			return multistep.ActionHalt
		}
	}

	if publicip_id, ok := state.Get("publicip_id").(string); ok {
		ui.Say(fmt.Sprintf("Linking temporary PublicIp %s to instance %s", publicip_id, vmId))
		request := oscgo.LinkPublicIpRequest{PublicIpId: &publicip_id, VmId: &vmId}
		_, err := oscconn.LinkPublicIp(ctx, request)
		if err != nil {
			state.Put("error", fmt.Errorf("error linking PublicIp to VM: %w", err))
			ui.Error(err.Error())
			return multistep.ActionHalt
		}
	}

	resp, err := oscconn.ReadVms(ctx, request)
	r := resp

	vms := ptr.From(r.Vms)
	if err != nil || len(vms) == 0 {
		err := errors.New("error finding source vm")
		state.Put("error", err)
		ui.Error(err.Error())
		return multistep.ActionHalt
	}
	vm := vms[0]

	if s.Debug {
		if vm.PublicDnsName != nil {
			ui.Say("Public DNS: " + ptr.From(vm.PublicDnsName))
		}

		if vm.PublicIp != nil {
			ui.Say("Public IP: " + ptr.From(vm.PublicIp))
		}
	}

	state.Put("vm", vm)
	// instance_id is the generic term used so that users can have access to the
	// instance id inside of the provisioners, used in step_provision.
	state.Put("instance_id", vmId)

	// If we're in a region that doesn't support tagging on vm creation,
	// do that now.

	if s.IsRestricted {
		oscTags.Report(ui)
		// Retry creating tags for about 2.5 minutes
		err = retry.Run(0.2, 30, 11, func(_ uint) (bool, error) {
			request := oscgo.CreateTagsRequest{
				Tags:        oscTags,
				ResourceIds: []string{vmId},
			}
			_, err := oscconn.CreateTags(ctx, request)
			if err == nil {
				return true, nil
			}
			// TODO: improve error
			return true, err
		})
		if err != nil {
			err := fmt.Errorf("error tagging source vm: %w", err)
			state.Put("error", err)
			ui.Error(err.Error())
			return multistep.ActionHalt
		}

		// Now tag volumes

		volumeIds := make([]string, 0)
		for _, v := range vm.BlockDeviceMappings {
			if bsu := v.Bsu; !reflect.DeepEqual(bsu, oscgo.BsuCreated{}) {
				volumeIds = append(volumeIds, bsu.VolumeId)
			}
		}

		if len(volumeIds) > 0 && s.VolumeTags.IsSet() {
			ui.Say("Adding tags to source BSU Volumes")

			volumeTags, err := s.VolumeTags.OSCTags(s.Ctx, rawRegion, state)
			if err != nil {
				err := fmt.Errorf("error tagging source BSU Volumes on %s: %w", vm.VmId, err)
				state.Put("error", err)
				ui.Error(err.Error())
				return multistep.ActionHalt
			}
			volumeTags.Report(ui)
			request := oscgo.CreateTagsRequest{
				ResourceIds: volumeIds,
				Tags:        volumeTags,
			}
			_, err = oscconn.CreateTags(ctx, request)
			if err != nil {
				err := fmt.Errorf("error tagging source BSU Volumes on %s: %w", vm.VmId, err)
				state.Put("error", err)
				ui.Error(err.Error())
				return multistep.ActionHalt
			}
		}
	}

	return multistep.ActionContinue
}

func (s *StepRunSourceVm) Cleanup(state multistep.StateBag) {
	oscconn := state.Get("osc").(*Client)
	ui := state.Get("ui").(packersdk.Ui)
	ctx := context.Background()

	// Terminate the source vm if it exists
	if s.vmId != "" {
		ui.Say("Terminating the source OUTSCALE vm...")
		_, err := oscconn.DeleteVms(ctx, oscgo.DeleteVmsRequest{
			VmIds: []string{s.vmId},
		})
		if err != nil {
			ui.Error("Error terminating vm, may still be around: " + err.Error())
			return
		}

		if err := waitUntilOscVmDeleted(ctx, oscconn, s.vmId); err != nil {
			ui.Error(err.Error())
		}
	}
}
