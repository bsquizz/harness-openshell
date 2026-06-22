package cmd

import (
	"fmt"
	"strings"

	"github.com/stackrox/harness-openshell/internal/gateway"
	"github.com/spf13/cobra"
)

func NewAttachCmd(harnessDir, cli string) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "attach NAME",
		Short: "Attach to a running agent sandbox",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			gw := gateway.New(cli)

			sandboxes, err := gw.SandboxStatus()
			if err != nil {
				return fmt.Errorf("listing sandboxes: %w", err)
			}

			var found *gateway.SandboxInfo
			for i := range sandboxes {
				if sandboxes[i].Name == name {
					found = &sandboxes[i]
					break
				}
			}
			if found == nil {
				return fmt.Errorf("sandbox %q not found", name)
			}
			if !strings.EqualFold(found.Phase, "running") && !strings.EqualFold(found.Phase, "ready") {
				return fmt.Errorf("sandbox %q is not running (phase: %s)", name, found.Phase)
			}

			return gw.SandboxConnect(name)
		},
	}

	return cmd
}
