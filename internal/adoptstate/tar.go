package adoptstate

import (
	"archive/tar"
	"bytes"
	"io"
)

func extractTarStd(b []byte) ([]byte, bool) {
	tr := tar.NewReader(bytes.NewReader(b))
	for {
		hdr, err := tr.Next()
		if err != nil {
			return nil, false
		}
		if hdr.FileInfo().IsDir() {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(tr, 4<<20+1))
		if err != nil || len(data) > 4<<20 {
			return nil, false
		}
		return data, true
	}
}
