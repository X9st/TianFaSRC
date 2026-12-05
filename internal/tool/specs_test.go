package tool

import "testing"

func TestBuiltinSpecsAreResolvable(t *testing.T) {
	for name, spec := range builtinSpecs {
		if spec.Description == "" {
			t.Errorf("%s: empty description", name)
		}
		if _, err := resolveSchema(spec.Schema); err != nil {
			t.Errorf("%s: %v (%s)", name, err, spec.Schema)
		}
	}
}

func TestBuiltinSpecsCoverEveryBuiltinTool(t *testing.T) {
	for _, name := range Names() {
		if _, ok := builtinSpecs[name]; !ok {
			t.Errorf("%s: missing native tool spec", name)
		}
	}
}
