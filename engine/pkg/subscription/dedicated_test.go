package subscription

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/mlz-vpn/mlz-vpn/engine/pkg/model"
)

// Wave 2.0.0: the dedicated flag must (a) survive feed conversion and
// (b) not change the canonical signed bytes of existing feeds, so the
// already-published feed.v1.json keeps verifying.
func TestDedicatedFeedNodeConversionAndCanonicalStability(t *testing.T) {
	nodes := convertFeedNodes([]model.FeedNode{
		{ID: "d1", Engine: model.CoreSingBox, Protocol: "vless", Region: "DE",
			Weight: 0.95, Dedicated: true,
			ConfigURI: "vless://11111111-1111-1111-1111-111111111111@ded.example.com:443?security=reality&sni=www.microsoft.com&pbk=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA&sid=abcd#MLZ-DE"},
		{ID: "p1", Engine: model.CoreSingBox, Protocol: "vless", Region: "NL",
			Weight:    0.8,
			ConfigURI: "vless://22222222-2222-2222-2222-222222222222@pub.example.com:443?security=reality&sni=www.microsoft.com&pbk=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA&sid=abcd#PUB"},
	})
	if len(nodes) != 2 {
		t.Fatalf("converted %d nodes", len(nodes))
	}
	if !nodes[0].Dedicated || nodes[1].Dedicated {
		t.Fatalf("dedicated flags lost: %+v", nodes)
	}

	plain, err := json.Marshal(model.FeedNode{ID: "x", Weight: 0.5, ConfigURI: "vless://a@b:443"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(plain), "dedicated") {
		t.Fatalf("non-dedicated node must marshal without the field (canonical stability): %s", plain)
	}
	marked, _ := json.Marshal(model.FeedNode{ID: "x", Weight: 0.5, ConfigURI: "vless://a@b:443", Dedicated: true})
	if !strings.Contains(string(marked), `"dedicated":true`) {
		t.Fatalf("dedicated node must marshal the flag: %s", marked)
	}
}
