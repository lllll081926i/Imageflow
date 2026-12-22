package upscale

import (
	"strings"
	"testing"
)

func TestProbeURLUsesConfiguredSourceAndPinnedResource(t *testing.T) {
	gh, err := ProbeURL(DownloadOptions{Source: "github"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(gh, "https://github.com/upscayl/upscayl/raw/"+UpscaylCommit+"/resources/models/") {
		t.Fatalf("github probe URL = %q", gh)
	}
	mirror, err := ProbeURL(DownloadOptions{Source: "mirror", Mirror: "https://mirror.example/"})
	if err != nil {
		t.Fatal(err)
	}
	if mirror != "https://mirror.example/"+gh {
		t.Fatalf("mirror probe URL = %q, want prefix + %q", mirror, gh)
	}
	if _, err := ProbeURL(DownloadOptions{Source: "mirror", Mirror: "http://bad.example/"}); err == nil {
		t.Fatal("invalid mirror must be rejected")
	}
}
