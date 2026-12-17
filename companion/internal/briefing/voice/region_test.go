// SPDX-License-Identifier: GPL-2.0-or-later

package voice

import (
	"net/http"
	"strings"
	"testing"
)

// SET-T04: the region travels in settings.json, which anyone with the card
// can edit. Whatever it says, the key only goes to Microsoft.
func TestAzureRegionHost(t *testing.T) {
	for _, r := range []string{"australiaeast", "evil.example/", "evil.example/x?", "evil.example#", "evil.example:443/", "me@evil.example",
		"evil.example\\", "evil.example%2f", "evil.example?x=", "//evil.example/", "evil.example\r\nHost: evil", " evil.example/ "} {
		c := NewCloud(Azure, nil, "").(*cloudEngine).with(Config{Region: r})
		req, err := http.NewRequest(http.MethodGet, c.base()+"/cognitiveservices/voices/list", nil)
		if err == nil && !strings.HasSuffix(req.URL.Hostname(), ".tts.speech.microsoft.com") {
			t.Errorf("%q goes to %s", r, req.URL.Host)
		}
		if r == "australiaeast" && err != nil {
			t.Error(err)
		}
	}
}
