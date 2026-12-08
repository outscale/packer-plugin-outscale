package common

import (
	"context"
	"fmt"

	"github.com/hashicorp/packer-plugin-sdk/multistep"
	packersdk "github.com/hashicorp/packer-plugin-sdk/packer"
	"github.com/outscale/goutils/sdk/ptr"
	oscgo "github.com/outscale/osc-sdk-go/services/osc/v3"
)

// StepCleanupVolumes cleans up any orphaned volumes that were not designated to
// remain after termination of the vm. These volumes are typically ones
// that are marked as "delete on terminate:false" in the source_ami of a build.
type StepCleanupVolumes struct {
	BlockDevices BlockDevices
}

// Run ...
func (s *StepCleanupVolumes) Run(_ context.Context, state multistep.StateBag) multistep.StepAction {
	// stepCleanupVolumes is for Cleanup only
	return multistep.ActionContinue
}

// Cleanup ...
func (s *StepCleanupVolumes) Cleanup(state multistep.StateBag) {
	ctx := context.Background()
	oscconn := state.Get("osc").(*Client)
	vmRaw := state.Get("vm")
	var vm oscgo.Vm
	if vmRaw != nil {
		vm = vmRaw.(oscgo.Vm)
	}
	ui := state.Get("ui").(packersdk.Ui)

	ui.Say("Cleaning up any extra volumes...")

	// Collect Volume information from the cached Vm as a map of volume-id
	// to device name, to compare with save list below
	vl := make([]string, 0, len(vm.BlockDeviceMappings))
	volList := make(map[string]string)
	for _, bdm := range vm.BlockDeviceMappings {
		vl = append(vl, bdm.Bsu.VolumeId)
		volList[bdm.Bsu.VolumeId] = bdm.DeviceName
	}

	// Using the volume list from the cached Vm, check with Outscale for up to
	// date information on them
	resp, err := oscconn.ReadVolumes(ctx, oscgo.ReadVolumesRequest{
		Filters: &oscgo.FiltersVolume{VolumeIds: &vl},
	})
	if err != nil {
		ui.Say(fmt.Sprintf("Error describing volumes: %s", err))
		return
	}

	// If any of the returned volumes are in a "deleting" stage or otherwise not
	// available, remove them from the list of volumes
	volumes := ptr.From(resp.Volumes)
	if len(volumes) == 0 {
		ui.Say("No volumes to clean up, skipping")
		return
	}

	for _, v := range volumes {
		if v.State != "available" {
			delete(volList, v.VolumeId)
		}
	}

	// Filter out any devices created as part of the launch mappings, since
	// we'll let outscale follow the `delete_on_vm_deletion` setting.
	for _, b := range s.BlockDevices.LaunchMappings {
		for volKey, volName := range volList {
			if volName == b.DeviceName {
				delete(volList, volKey)
			}
		}
	}

	// Destroy remaining volumes
	for k := range volList {
		ui.Say(fmt.Sprintf("Destroying volume (%s)...", k))
		request := oscgo.DeleteVolumeRequest{
			VolumeId: k,
		}
		_, err := oscconn.DeleteVolume(ctx, request)
		if err != nil {
			ui.Say(fmt.Sprintf("Error deleting volume: %s", err))
		}
	}
}
