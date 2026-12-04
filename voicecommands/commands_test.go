package voicecommands

import "testing"

func TestReplace(t *testing.T) {
	r := New([]Command{
		{Trigger: "punto", Replacement: "."},
		{Trigger: "punto fermo", Replacement: ". "},
		{Trigger: "a capo", Replacement: "\n"},
		{Trigger: "lettera maiuscola", Replacement: "#M"},
	})
	for input, want := range map[string]string{
		"PUNTO FERMO?":            ". ",
		"Ho finito, punto fermo?": "Ho finito. ",
		"sottopunto puntone":      "sottopunto puntone",
		"punto fermox":            ". fermox",
		"Uno a capo due":          "Uno \n due",
		"lettera maiuscola è":     "È",
	} {
		if got := r.Replace(input); got != want {
			t.Errorf("Replace(%q) = %q; want %q", input, got, want)
		}
	}
}
