// Package mtls builds the TLS config for both ends of a proxy-to-backend link: each side
// shows a certificate and accepts only peers whose certificate comes from the same CA.
package mtls

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"os"
)

func Config(certFile, keyFile, caFile string) (*tls.Config, error) {
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, err
	}
	ca, err := os.ReadFile(caFile)
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(ca) {
		return nil, errors.New("mtls: no certificate in " + caFile)
	}
	return &tls.Config{
		Certificates: []tls.Certificate{cert},
		RootCAs:      pool, // used when dialing: which servers to trust
		ClientCAs:    pool, // used when accepting: which clients to trust
		ClientAuth:   tls.RequireAndVerifyClientCert,
		MinVersion:   tls.VersionTLS13,
	}, nil
}
