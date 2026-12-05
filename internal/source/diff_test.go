package source

import "testing"

func TestCompareFilesClassifiesChanges(t *testing.T) {
	diff := compareFiles("before", "after", []File{{Path: "old.go", SHA256: "1"}, {Path: "changed.go", SHA256: "2"}, {Path: "same.go", SHA256: "3"}}, []File{{Path: "new.go", SHA256: "4"}, {Path: "changed.go", SHA256: "5"}, {Path: "same.go", SHA256: "3"}})
	if len(diff.Added) != 1 || diff.Added[0].Path != "new.go" || len(diff.Removed) != 1 || diff.Removed[0].Path != "old.go" || len(diff.Changed) != 1 || diff.Changed[0].Path != "changed.go" || diff.UnchangedCount != 1 {
		t.Fatalf("diff=%+v", diff)
	}
}
