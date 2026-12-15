package linuxpkg

import (
	"crypto/ed25519"
	"crypto/sha256"
	"fmt"
	"io"
	"strings"
	"testing"
)

func TestPackageSignatureBindsTargetAndBytes(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	p := Package{Version: "0.4.5", Format: "deb", Arch: "amd64", Size: 3, SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("deb")))}
	p.Sign(priv)
	if err := p.Verify(pub, p.Version, p.Arch, p.Format); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*Package){
		func(q *Package) { q.Version = "0.4.6" },
		func(q *Package) { q.Arch = "arm64" },
		func(q *Package) { q.Format = "rpm" },
		func(q *Package) { q.Size++ },
		func(q *Package) { q.SHA256 = strings.Repeat("0", 64) },
		func(q *Package) { q.Signature = "" },
	} {
		q := p
		change(&q)
		if q.Verify(pub, q.Version, q.Arch, q.Format) == nil {
			t.Fatal("accepted altered descriptor", q)
		}
	}
	for _, data := range []string{"deb", "de", "debx", "rpm"} {
		if err := p.CopyVerified(io.Discard, strings.NewReader(data)); (err == nil) != (data == "deb") {
			t.Fatal(data, err)
		}
	}
	p.Version = "../test"
	p.Sign(priv)
	if p.Filename() != "" || p.Verify(pub, p.Version, p.Arch, p.Format) == nil {
		t.Fatal("unsafe version")
	}
}
