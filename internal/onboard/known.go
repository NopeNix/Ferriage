package onboard

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"

	"github.com/NopeNix/Ferriage/internal/api"
	"golang.org/x/crypto/ssh"
)

// RegisterKnown serves GET /hosts/known (ADR 0038,
// read-only 2A): the pinned SSH host keys this peer
// trusts, with SHA256 fingerprints recomputed from
// the stored key bytes.
func RegisterKnown(mux *http.ServeMux, stateDir string) {
	mux.HandleFunc("GET /hosts/known", func(w http.ResponseWriter, r *http.Request) {
		pinned := false
		var path string
		if pin := os.Getenv("FERRIAGE_SSH_KNOWN_HOSTS"); pin != "" {
			pinned = true
			path = pin
		} else {
			if stateDir == "" {
				stateDir = "./stacks"
			}
			path = filepath.Join(stateDir, ".ferriage", "known_hosts")
		}
		kh, err := loadKnownHosts(path)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "read known_hosts: "+err.Error())
			return
		}
		hosts := make([]api.KnownHostEntry, 0)
		for host, keys := range kh.byHost {
			for algo, b64 := range keys {
				fp := ""
				if key, _, _, _, err := ssh.ParseAuthorizedKey([]byte(algo + " " + b64 + "\n")); err == nil {
					fp = fingerprint(key)
				}
				hosts = append(hosts, api.KnownHostEntry{Host: host, Algorithm: algo, Fingerprint: fp})
			}
		}
		sort.Slice(hosts, func(i, j int) bool {
			if hosts[i].Host != hosts[j].Host {
				return hosts[i].Host < hosts[j].Host
			}
			return hosts[i].Algorithm < hosts[j].Algorithm
		})
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(api.KnownHostsResponse{Hosts: hosts, Pinned: pinned})
	})
}
