package buildinfo

import "testing"

// TestPick: a stamped version wins over build metadata; without one, the
// module version answers; placeholders from either build path fall back to dev.
func TestPick(t *testing.T) {
	cases := []struct {
		name           string
		stamped, modul string
		want           string
	}{
		{"stamped wins", "v0.6.0", "v0.5.1", "v0.6.0"},
		{"module version without stamp", "dev", "v0.5.1", "v0.5.1"},
		{"go install placeholder", "dev", "(devel)", "dev"},
		{"empty build info", "dev", "", "dev"},
		{"stamped dev with module dev", "dev", "dev", "dev"},
		{"empty stamp falls back to module", "", "v0.5.1", "v0.5.1"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if got := pick(test.stamped, test.modul); got != test.want {
				t.Errorf("pick(%q, %q) = %q, want %q", test.stamped, test.modul, got, test.want)
			}
		})
	}
}

// TestRequested: -version and --version are recognized even after an unknown
// flag, while values of other flags, flag parsing stops and help requests are
// not mistaken for a version query.
func TestRequested(t *testing.T) {
	cases := []struct {
		name       string
		args       []string
		valueFlags []string
		want       bool
	}{
		{"none", nil, nil, false},
		{"bare", []string{"-version"}, nil, true},
		{"double dash", []string{"--version"}, nil, true},
		{"true value", []string{"-version=true"}, nil, true},
		{"false value", []string{"-version=false"}, nil, false},
		{"after unknown flag", []string{"-bogus", "-version"}, nil, true},
		{"after string flag", []string{"-table", "table.json", "-version"}, []string{"table"}, true},
		{"as flag value", []string{"-out", "-version"}, []string{"out"}, false},
		{"as attached flag value", []string{"-out=-version"}, []string{"out"}, false},
		{"after attached flag value", []string{"-out=report.json", "-version"}, []string{"out"}, true},
		{"after terminator", []string{"--", "-version"}, nil, false},
		{"after positional", []string{"extra", "-version"}, nil, false},
		{"help first", []string{"-h", "-version"}, nil, false},
		{"version before help", []string{"-version", "-help"}, nil, true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if got := Requested(test.args, test.valueFlags...); got != test.want {
				t.Errorf("Requested(%q) = %v, want %v", test.args, got, test.want)
			}
		})
	}
}

// TestString: the package default reports "dev" unless a build stamped or
// installed a version, and String never returns an empty string.
func TestString(t *testing.T) {
	original := Version
	t.Cleanup(func() { Version = original })

	Version = "dev"
	if got := String(); got == "" {
		t.Error("String returned an empty version")
	}
	Version = "v9.9.9"
	if got := String(); got != "v9.9.9" {
		t.Errorf("String = %q, want the stamped version", got)
	}
}
