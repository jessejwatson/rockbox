// SPDX-License-Identifier: GPL-2.0-or-later

package config

import "testing"

func TestHideLogin(t *testing.T) {
	for in, want := range map[string]string{
		"https://pods.example/feed.xml?format=mp3":     "https://pods.example/feed.xml?format=mp3",
		"https://me:pw@Pods.example/a%20b":             "https://***@Pods.example/a%20b",
		"https://pods.example/x?a=1&auth=T0K&b=2":      "https://pods.example/x?a=1&auth=***&b=2",
		"https://pods.example/x?access_token=T0K#part": "https://pods.example/x?access_token=***",
		"https://me:pw@pods.example:8443/x?apiKey=T0K": "https://***@pods.example:8443/x?apiKey=***",
		"https://bad.example/%zz?token=T0K":            "https://***",
		"not a url token=x":                            "not a url token=x",
	} {
		got := HideLogin(in)
		if got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
		if HideLogin(got) != got {
			t.Errorf("%s changes again: %s", got, HideLogin(got))
		}
		if !SameFeed(in, got) || !SameFeed(got, in) {
			t.Errorf("%s isn't %s", got, in)
		}
	}
	if SameFeed("https://p.example/x?auth=A", "https://p.example/x?auth=B") || SameFeed("https://***@p.example/x", "https://p.example/x") ||
		SameFeed("https://***@p.example/x", "https://a:b@p.example/y") {
		t.Error("different feeds are the same")
	}
	if got := HideLogins(`msg="Get \"https://a:b@x.example/f?token=T\": refused" feed=https://ok.example/`); got !=
		`msg="Get \"https://***@x.example/f?token=***\": refused" feed=https://ok.example/` {
		t.Error(got)
	}
}
