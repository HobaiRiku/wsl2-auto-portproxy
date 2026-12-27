package service

import "context"

// Running names the installed distributions that are running, without starting
// any.
func (s Scanner) Running(ctx context.Context) ([]string, error) {
	installed, err := s.Distros(ctx)
	if err != nil {
		return nil, err
	}
	out, err := s.list(ctx, "--list", "--running", "--quiet")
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
