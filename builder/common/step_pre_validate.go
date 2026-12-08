package common

import (
	"context"
	"fmt"

	"github.com/hashicorp/packer-plugin-sdk/multistep"
	packersdk "github.com/hashicorp/packer-plugin-sdk/packer"
	"github.com/outscale/goutils/sdk/ptr"
	oscgo "github.com/outscale/osc-sdk-go/services/osc/v3"
)

// StepPreValidate provides an opportunity to pre-validate any configuration for
// the build before actually doing any time consuming work
type StepPreValidate struct {
	DestOmiName     string
	ForceDeregister bool
	API             string
}

func (s *StepPreValidate) Run(ctx context.Context, state multistep.StateBag) multistep.StepAction {
	ui := state.Get("ui").(packersdk.Ui)
	if s.ForceDeregister {
		ui.Say("Force Deregister flag found, skipping prevalidating OMI Name")
		return multistep.ActionContinue
	}

	var (
		conn   = state.Get("osc").(*Client)
		images []any
	)

	ui.Say("Prevalidating OMI Name: " + s.DestOmiName)

	accountResp, err := conn.ReadAccounts(ctx, oscgo.ReadAccountsRequest{})
	accounts := ptr.From(accountResp.Accounts)
	if err != nil || len(accounts) == 0 {
		err := fmt.Errorf("error querying outscale account: %w", err)
		state.Put("error", err)
		ui.Error(err.Error())
		return multistep.ActionHalt
	}

	resp, err := conn.ReadImages(ctx, oscgo.ReadImagesRequest{
		Filters: &oscgo.FiltersImage{
			ImageNames: &[]string{s.DestOmiName},
			AccountIds: &[]string{ptr.From(accounts[0].AccountId)},
		},
	})
	if err != nil {
		err := fmt.Errorf("error querying OMI: %w", err)
		state.Put("error", err)
		ui.Error(err.Error())
		return multistep.ActionHalt
	}

	for _, omi := range ptr.From(resp.Images) {
		if ptr.From(omi.ImageName) == s.DestOmiName {
			images = append(images, omi)
		}
	}

	if len(images) > 0 {
		err := fmt.Errorf("error: name conflicts with an existing OMI: %s", s.DestOmiName)
		state.Put("error", err)
		ui.Error(err.Error())
		return multistep.ActionHalt
	}

	return multistep.ActionContinue
}

func (s *StepPreValidate) Cleanup(multistep.StateBag) {}
