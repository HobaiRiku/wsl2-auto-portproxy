package service

import "context"

// RunningDistros names the installed distributions that are running, without
// starting any.
func RunningDistros(ctx context.Context, runner Runner) ([]string, error) {
	installed, err := (Scanner{Runner: runner}).Distros(ctx)
	if err != nil {
		return nil, err
	}
	out, err := runner.Output(ctx, "--list", "--running", "--quiet")
	if err != nil {
		return nil, err
	}
	// Match installed names: the output may be a localized "none running" text.
	names, running := parseLines(decodeWslOutput(out)), []string{}
	for _, d := range installed {
		if containsFold(names, d.Name) {
			running = append(running, d.Name)
		}
	}
	return running, nil
}

// DecodeOutput converts what wsl.exe printed to text.
func DecodeOutput(b []byte) string { return decodeWslOutput(b) }
