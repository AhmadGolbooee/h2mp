package server

import (
	"crypto/tls"
	"os"
	"sync"
)

// certificateReloader serves the panel TLS certificate from fixed files and
// reloads it automatically when the files are atomically replaced (for example
// after ACME certificate renewal). A failed reload keeps serving the last
// known-good certificate instead of dropping every TLS handshake.
type certificateReloader struct {
	certPath string
	keyPath  string

	mu       sync.Mutex
	current  *tls.Certificate
	certInfo os.FileInfo
	keyInfo  os.FileInfo
}

func newCertificateReloader(certPath, keyPath string) (*certificateReloader, error) {
	r := &certificateReloader{certPath: certPath, keyPath: keyPath}
	if _, err := r.loadLocked(); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *certificateReloader) loadLocked() (*tls.Certificate, error) {
	certInfo, err := os.Stat(r.certPath)
	if err != nil {
		return nil, err
	}
	keyInfo, err := os.Stat(r.keyPath)
	if err != nil {
		return nil, err
	}
	if r.current != nil &&
		os.SameFile(certInfo, r.certInfo) &&
		os.SameFile(keyInfo, r.keyInfo) &&
		certInfo.ModTime().Equal(r.certInfo.ModTime()) && certInfo.Size() == r.certInfo.Size() &&
		keyInfo.ModTime().Equal(r.keyInfo.ModTime()) && keyInfo.Size() == r.keyInfo.Size() {
		return r.current, nil
	}
	pair, err := tls.LoadX509KeyPair(r.certPath, r.keyPath)
	if err != nil {
		return nil, err
	}
	r.current = &pair
	r.certInfo = certInfo
	r.keyInfo = keyInfo
	return r.current, nil
}

// GetCertificate implements tls.Config.GetCertificate.
func (r *certificateReloader) GetCertificate(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	cert, err := r.loadLocked()
	if err != nil {
		if r.current != nil {
			return r.current, nil
		}
		return nil, err
	}
	return cert, nil
}
