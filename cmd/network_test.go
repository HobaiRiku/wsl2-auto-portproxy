package cmd

import (
	"io"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestNetworkSwitchArguments(t *testing.T) {
	for _, args := range [][]string{{"set"}, {"set", "bridged"}, {"set", "mirrored", "nat"}, {"set", "Mirrored;calc"}, {"restore", "nat"}, {"set", "nat", "--force"}} {
		root := &cobra.Command{Use: "network", SilenceUsage: true, SilenceErrors: true}
		o := &options{home: t.TempDir()}
		root.AddCommand(o.networkSwitchCommands()...)
		root.SetOut(io.Discard)
		root.SetErr(io.Discard)
		root.SetIn(strings.NewReader("mirrored\n"))
		root.SetArgs(args)
		if err := root.Execute(); err == nil || strings.Contains(err.Error(), "only available on Windows") {
			t.Errorf("%q: %v", args, err)
		}
	}
}
