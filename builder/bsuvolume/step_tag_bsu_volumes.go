package bsuvolume

import (
	"context"
	"fmt"

	"github.com/hashicorp/packer-plugin-sdk/multistep"
	packersdk "github.com/hashicorp/packer-plugin-sdk/packer"
	"github.com/hashicorp/packer-plugin-sdk/template/interpolate"
	oscgo "github.com/outscale/osc-sdk-go/services/osc/v3"
	osccommon "github.com/outscale/packer-plugin-outscale/builder/common"
)

type stepTagBSUVolumes struct {
	VolumeMapping []BlockDevice
	RawRegion     string
	Ctx           interpolate.Context
}

func (s *stepTagBSUVolumes) Run(
	ctx context.Context,
	state multistep.StateBag,
) multistep.StepAction {
	oscconn := state.Get("osc").(*osccommon.Client)
	vm := state.Get("vm").(oscgo.Vm)
	ui := state.Get("ui").(packersdk.Ui)

	volumes := make(BsuVolumes)
	for _, instanceBlockDevices := range vm.BlockDeviceMappings {
		for _, configVolumeMapping := range s.VolumeMapping {
			if configVolumeMapping.DeviceName == instanceBlockDevices.DeviceName {
				volumes[s.RawRegion] = append(
					volumes[s.RawRegion],
					instanceBlockDevices.Bsu.VolumeId,
				)
			}
		}
	}
	state.Put("bsuvolumes", volumes)

	if len(s.VolumeMapping) > 0 {
		ui.Say("Tagging BSU volumes...")

		toTag := map[string][]oscgo.ResourceTag{}
		for _, mapping := range s.VolumeMapping {
			if len(mapping.Tags) == 0 {
				ui.Say(fmt.Sprintf("No tags specified for volume on %s...", mapping.DeviceName))
				continue
			}

			tags, err := mapping.Tags.OSCTags(s.Ctx, s.RawRegion, state)
			if err != nil {
				err := fmt.Errorf("error tagging device %s with %w", mapping.DeviceName, err)
				state.Put("error", err)
				ui.Error(err.Error())
				return multistep.ActionHalt
			}
			tags.Report(ui)

			for _, v := range vm.BlockDeviceMappings {
				if v.DeviceName == mapping.DeviceName {
					toTag[v.Bsu.VolumeId] = tags
				}
			}
		}

		for volumeId, tags := range toTag {
			request := oscgo.CreateTagsRequest{
				ResourceIds: []string{volumeId},
				Tags:        tags,
			}
			_, err := oscconn.CreateTags(ctx, request)
			if err != nil {
				err := fmt.Errorf(
					"error tagging BSU Volume %s on %s: %w",
					volumeId,
					vm.VmId,
					err,
				)
				state.Put("error", err)
				ui.Error(err.Error())
				return multistep.ActionHalt
			}
		}
	}

	return multistep.ActionContinue
}

func (s *stepTagBSUVolumes) Cleanup(state multistep.StateBag) {
	// No cleanup...
}
