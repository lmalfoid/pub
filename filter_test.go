package main

import "testing"

func TestOffending(t *testing.T) {
	for text, want := range map[string]bool{
		"What the fuck is he doing":           true,
		"fuuuuck":                             true,
		"f u c k this":                        true,
		"5h1t, he lied":                       true,
		"motherfucking Malfoy":                true,
		"he's a dickhead":                     true,
		"they should just shag already":       true,
		"so horny for this chapter":           true,
		"Scunthorpe is in England":            false,
		"a cocktail before the assassination": false,
		"bloody hell, Ron, you git":           false,
		"bugger off, you arse":                false,
		"the damn bastard got away":           false,
		"Hancock passes the class":            false,
		"cumulative cumbersome sexting? no":   false,
		"I can't tell who this is":            false,
		"she bobs her head":                   false,
		"an annal of the house":               false,
		"Lucretia cocks her head":             false,
		"a Wankel engine":                     false,
		"wanking about":                       true,
	} {
		if got := offending(text) != ""; got != want {
			t.Errorf("offending(%q) = %q, want offending %v", text, offending(text), want)
		}
	}
}
