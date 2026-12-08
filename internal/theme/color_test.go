package theme

import "testing"

func TestReadHexColorReadsEveryHexForm(t *testing.T) {
	for _, written := range []string{"#a1c", "#a1cf", "#aa11cc", "#aa11cc80"} {
		if got := WriteHex(readHexColor(written)); got != "#aa11cc" {
			t.Errorf("readHexColor(%q) = %s, wanted #aa11cc", written, got)
		}
	}
}
