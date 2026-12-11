package mobile

import (
	"context"
	"encoding/base64"
	"testing"
)

type testSSHResolver string

func (r testSSHResolver) ResolveSSHCredentials(string) string { return string(r) }

func TestAndroidSSHCredentialProviderRejectsMissingAndAmbiguousCredentials(t *testing.T) {
	for name, payload := range map[string]string{
		"empty":     `{}`,
		"ambiguous": `{"password":"pw","private_key_base64":"a2V5"}`,
		"bad_key":   `{"private_key_base64":"%%%"}`,
	} {
		t.Run(name, func(t *testing.T) {
			provider := androidSSHCredentialProvider{resolver: testSSHResolver(payload)}
			if _, err := provider.ResolveSSHCredentials(context.Background(), "node-1"); err == nil {
				t.Fatal("expected invalid credential payload to fail closed")
			}
		})
	}
}

func TestAndroidSSHCredentialProviderDecodesPrivateKey(t *testing.T) {
	key := []byte("test-private-key-material")
	payload := `{"private_key_base64":"` + base64.StdEncoding.EncodeToString(key) + `"}`
	provider := androidSSHCredentialProvider{resolver: testSSHResolver(payload)}
	got, err := provider.ResolveSSHCredentials(context.Background(), "node-1")
	if err != nil {
		t.Fatal(err)
	}
	if string(got.PrivateKey) != string(key) || got.Password != "" {
		t.Fatal("private-key credential was not decoded exactly")
	}
}

func TestAndroidSSHCredentialProviderHonorsCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	provider := androidSSHCredentialProvider{resolver: testSSHResolver(`{"password":"pw"}`)}
	if _, err := provider.ResolveSSHCredentials(ctx, "node-1"); err == nil {
		t.Fatal("expected cancelled context to abort credential resolution")
	}
}
