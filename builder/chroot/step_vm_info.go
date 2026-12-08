package chroot

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/hashicorp/packer-plugin-sdk/multistep"
	packersdk "github.com/hashicorp/packer-plugin-sdk/packer"
	"github.com/outscale/goutils/sdk/metadata"
	"github.com/outscale/goutils/sdk/ptr"
	oscgo "github.com/outscale/osc-sdk-go/services/osc/v3"
	osccommon "github.com/outscale/packer-plugin-outscale/builder/common"
)

// StepVmInfo verifies that this builder is running on an Outscale vm.
type StepVmInfo struct{}

func (s *StepVmInfo) Run(ctx context.Context, state multistep.StateBag) multistep.StepAction {
	oscconn := state.Get("osc").(*osccommon.Client)
	// session := state.Get("clientConfig").(*session.Session)
	ui := state.Get("ui").(packersdk.Ui)

	// Get our own vm ID
	ui.Say("Gathering information about this Outscale vm...")

	vmId, err := metadata.GetInstanceID(ctx)
	if err != nil {
		err := errors.New("error retrieving the ID of the vm Packer is running on.\n" +
			"Please verify Packer is running on a proper Outscale vm")
		state.Put("error", err)
		ui.Error(err.Error())
		return multistep.ActionHalt
	}

	log.Printf("[DEBUG] VmID got: %s", string(vmId))

	// Query the entire vm metadata
	resp, err := oscconn.ReadVms(ctx, oscgo.ReadVmsRequest{
		Filters: &oscgo.FiltersVm{
			VmIds: &[]string{string(vmId)},
		},
	})
	if err != nil {
		err := fmt.Errorf("error getting vm data: %w", err)
		state.Put("error", err)
		ui.Error(err.Error())
		return multistep.ActionHalt
	}

	vmsResp := ptr.From(resp.Vms)
	if len(vmsResp) == 0 {
		err := errors.New("error getting vm data: no vm found")
		state.Put("error", err)
		ui.Error(err.Error())
		return multistep.ActionHalt
	}

	vm := vmsResp[0]
	state.Put("vm", vm)

	return multistep.ActionContinue
}

func (s *StepVmInfo) Cleanup(multistep.StateBag) {}
