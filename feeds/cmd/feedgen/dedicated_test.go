package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Wave 2.0.0: dedicated entries come only from the owner file, are marked
// in the signed feed, and must pass the same publish policy as public
// nodes. Test URIs use example.com and a throwaway UUID — no real server.
const dedicatedURI = "vless://33333333-3333-3333-3333-333333333333@ded.example.com:443?security=reality&sni=www.microsoft.com&pbk=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA&sid=abcd&fp=chrome#MLZ-DE-1"

func TestLoadDedicatedNodesAndFeedMarking(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dedicated.txt")
	if err := os.WriteFile(path, []byte("# MLZ dedicated (test)\n"+dedicatedURI+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	nodes, err := loadDedicatedNodes(path)
	if err != nil {
		t.Fatalf("loadDedicatedNodes: %v", err)
	}
	if len(nodes) != 1 || !nodes[0].Dedicated {
		t.Fatalf("nodes = %+v", nodes)
	}
	payload := BuildAndSignFeed(nodes, nil, time.Now())
	if len(payload.Nodes) != 1 || !payload.Nodes[0].Dedicated {
		t.Fatalf("feed node not marked dedicated: %+v", payload.Nodes)
	}
}

func TestLoadDedicatedNodesRejectsInsecure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dedicated.txt")
	bad := "trojan://pw@ded.example.com:443?allowInsecure=1#bad\n"
	if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadDedicatedNodes(path); err == nil {
		t.Fatal("insecure dedicated entry must be rejected, not published")
	}
}

func TestMergeDedicatedEmptyPathIsNoop(t *testing.T) {
	if got := mergeDedicated(nil, ""); len(got) != 0 {
		t.Fatalf("empty dedicated path must be a no-op, got %v", got)
	}
}
