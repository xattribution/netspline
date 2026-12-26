package setting

import "testing"

func TestBothNames(t *testing.T) {
	env := func(k string) string {
		return map[string]string{"BURROW_ADDR": ":1", "NETSPLINE_ADDR": ":2", "BURROW_DATA": " /old ", "NETSPLINE_DATA": " ", "NETSPLINE_DROP": "/new", "BURROW_JOIN": "x", "BURROW_JOIN_X": ""}[k]
	}
	get := From(env)
	for name, want := range map[string]string{"NETSPLINE_ADDR": ":2", "NETSPLINE_DATA": "/old", "NETSPLINE_DROP": "/new", "NETSPLINE_STATE": "", "HOME": ""} {
		if got := get(name); got != want {
			t.Errorf("%s is %q, not %q", name, got, want)
		}
	}
	if got := WordsFrom("Remove NETSPLINE_JOIN, keep NETSPLINE_ADDR. NETSPLINE_JOIN_X and NETSPLINE_NAME aren't set", env); got != "Remove BURROW_JOIN, keep NETSPLINE_ADDR. NETSPLINE_JOIN_X and NETSPLINE_NAME aren't set" {
		t.Error(got)
	}
	t.Setenv("BURROW_NAME", "Attic")
	if Get("NETSPLINE_NAME") != "Attic" || Words("NETSPLINE_NAME") != "BURROW_NAME" {
		t.Error("not from this program's environment")
	}
}
