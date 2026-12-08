package common

import (
	"context"
	"fmt"
	"os"
	"runtime"

	"github.com/hashicorp/packer-plugin-sdk/communicator"
	"github.com/hashicorp/packer-plugin-sdk/multistep"
	packersdk "github.com/hashicorp/packer-plugin-sdk/packer"
	"github.com/outscale/goutils/sdk/ptr"
	oscgo "github.com/outscale/osc-sdk-go/services/osc/v3"
)

type StepKeyPair struct {
	Debug        bool
	Comm         *communicator.Config
	DebugKeyPath string

	doCleanup bool
}

func (s *StepKeyPair) Run(ctx context.Context, state multistep.StateBag) multistep.StepAction {
	ui := state.Get("ui").(packersdk.Ui)

	if s.Comm.SSHPrivateKeyFile != "" {
		ui.Say("Using existing SSH private key")
		privateKeyBytes, err := s.Comm.ReadSSHPrivateKeyFile()
		if err != nil {
			state.Put("error", err)
			return multistep.ActionHalt
		}

		s.Comm.SSHPrivateKey = privateKeyBytes

		return multistep.ActionContinue
	}

	if s.Comm.SSHAgentAuth && s.Comm.SSHKeyPairName == "" {
		ui.Say("Using SSH Agent with key pair in Source OMI")
		return multistep.ActionContinue
	}

	if s.Comm.SSHAgentAuth && s.Comm.SSHKeyPairName != "" {
		ui.Say("Using SSH Agent for existing key pair " + s.Comm.SSHKeyPairName)
		return multistep.ActionContinue
	}

	if s.Comm.SSHTemporaryKeyPairName == "" {
		ui.Say("Not using temporary keypair")
		s.Comm.SSHKeyPairName = ""
		return multistep.ActionContinue
	}

	conn := state.Get("osc").(*Client)

	ui.Say("Creating temporary keypair: " + s.Comm.SSHTemporaryKeyPairName)

	req := oscgo.CreateKeypairRequest{
		KeypairName: s.Comm.SSHTemporaryKeyPairName,
	}
	resp, err := conn.CreateKeypair(ctx, req)
	if err != nil {
		state.Put("error", fmt.Errorf("error creating temporary keypair: %w", err))
		return multistep.ActionHalt
	}

	s.doCleanup = true

	// Set some data for use in future steps
	s.Comm.SSHKeyPairName = s.Comm.SSHTemporaryKeyPairName
	privateKey := ptr.From(resp.Keypair.PrivateKey)
	s.Comm.SSHPrivateKey = []byte(privateKey)

	// If we're in debug mode, output the private key to the working
	// directory.
	if s.Debug {
		ui.Say("Saving key for debug purposes: " + s.DebugKeyPath)
		f, err := os.Create(s.DebugKeyPath)
		if err != nil {
			state.Put("error", fmt.Errorf("error saving debug key: %w", err))
			return multistep.ActionHalt
		}

		// Write the key out
		if _, err := f.Write([]byte(privateKey)); err != nil {
			state.Put("error", fmt.Errorf("error saving debug key: %w", err))
			err = f.Close()
			if err != nil {
				state.Put("error", fmt.Errorf("error closing debug key: %w", err))
			}

			return multistep.ActionHalt
		}

		// Chmod it so that it is SSH ready
		if runtime.GOOS != "windows" {
			if err := f.Chmod(0o600); err != nil {
				state.Put("error", fmt.Errorf("error setting permissions of debug key: %w", err))
				err = f.Close()
				if err != nil {
					state.Put("error", fmt.Errorf("error closing debug key: %w", err))
				}

				return multistep.ActionHalt
			}
		}

		err = f.Close()
		if err != nil {
			state.Put("error", fmt.Errorf("error closing debug key: %w", err))
		}
	}

	return multistep.ActionContinue
}

func (s *StepKeyPair) Cleanup(state multistep.StateBag) {
	if !s.doCleanup {
		return
	}

	var (
		conn = state.Get("osc").(*Client)
		ui   = state.Get("ui").(packersdk.Ui)
	)

	// Remove the keypair
	ui.Say("Deleting temporary keypair...")

	request := oscgo.DeleteKeypairRequest{
		KeypairName: &s.Comm.SSHTemporaryKeyPairName,
	}
	_, err := conn.DeleteKeypair(context.Background(), request)
	if err != nil {
		ui.Error("Error cleaning up keypair. Please delete the key manually: " + s.Comm.SSHTemporaryKeyPairName)
	}

	// Also remove the physical key if we're debugging.
	if s.Debug {
		if err := os.Remove(s.DebugKeyPath); err != nil {
			ui.Error(fmt.Sprintf(
				"Error removing debug key '%s': %s", s.DebugKeyPath, err.Error(),
			))
		}
	}
}
