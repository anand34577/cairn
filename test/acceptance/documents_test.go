package acceptance

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cairn/internal/brain"
)

// Word and Excel files that Cairn makes are whole, and it can read them again.
func TestAT29_MadeDocumentsAreWhole(t *testing.T) {
	t.Parallel()
	k := newKit(t, priced)
	dir := k.share(true)
	for name, in := range map[string]struct{ text, want string }{
		"plan.docx":  {"# Spring plan\n\nTulips come **first**.", "Tulips come first"},
		"bills.xlsx": {"customer,amount\nRosa,12.50\nAnil,7\nTotal,=SUM(B2:B3)", "Rosa"},
	} {
		p := filepath.Join(dir, name)
		var read string
		k.script(func(_ context.Context, r brain.Request) (brain.Reply, error) {
			switch round(r) {
			case 0:
				return use("file.write", m{"path": p, "text": in.text}), nil
			case 1:
				return use("file.read", m{"path": p}), nil
			}
			read = lastResult(r)
			return says("ok"), nil
		})
		task := k.until(k.ask(k.chat(), "make "+name).ID, "finished")
		if info, err := os.Stat(p); err != nil || info.Size() < 500 || task.Proof != "checked" {
			t.Errorf("%s: %v %v %s", name, info, err, task.Proof)
			continue
		}
		z, err := zip.OpenReader(p)
		k.must(err)
		for _, f := range z.File {
			r, err := f.Open()
			k.must(err)
			_ = r.Close()
		}
		k.must(z.Close())
		if !strings.Contains(read, in.want) {
			t.Errorf("%s reads as %q", name, read)
		}
	}
}
