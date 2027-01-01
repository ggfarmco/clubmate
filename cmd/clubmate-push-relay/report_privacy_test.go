package main

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/pkg/report"
)

func TestAStoredReportNamesNeitherTheAccountNorTheAddressOfItsSender(t *testing.T) {
	dir := t.TempDir()
	reports, err := openStore(dir, reportQuota, anonReportQuota)
	require.NoError(t, err)
	f := newFixture(t, func(r *relay) {
		r.bans, r.reports, r.limits = &bans{}, reports, newReportLimits(r.now)
		r.seen, r.senders, r.active = newReplayCache(), newSenderIDs(), newInflight()
		r.uploads, r.macUploads, r.grace = make(chan struct{}, 1), make(chan struct{}, 1), time.Minute
	})
	pub, priv, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	for _, text := range []string{"one", "two"} {
		var body bytes.Buffer
		zw := zip.NewWriter(&body)
		w, err := zw.Create(report.MetaName)
		require.NoError(t, err)
		_, err = w.Write([]byte(`{"text":"` + text + `"}`))
		require.NoError(t, err)
		require.NoError(t, zw.Close())
		req, err := http.NewRequest(http.MethodPost, f.url+"/v1/reports", bytes.NewReader(body.Bytes()))
		require.NoError(t, err)
		req.Header.Set("X-Forwarded-For", "203.0.113.5")
		report.Sign(req, priv, body.Bytes(), time.Unix(1_800_000_000, 0))
		res, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		require.NoError(t, res.Body.Close())
		require.Equal(t, http.StatusCreated, res.StatusCode)
	}
	metas, err := filepath.Glob(filepath.Join(dir, "*", metaFile))
	require.NoError(t, err)
	require.Len(t, metas, 2)
	kept := f.logs.String()
	for _, m := range metas {
		raw, err := os.ReadFile(m)
		require.NoError(t, err)
		kept += string(raw)
	}
	list, err := reports.list("", 10)
	require.NoError(t, err)
	require.Len(t, list, 2)
	require.NotContains(t, kept, "203.0.113.5")
	require.NotContains(t, kept, hex.EncodeToString(pub)[:8])
	require.Equal(t, list[0].Sender, list[1].Sender)
	require.NotEqual(t, list[0].Sender, newSenderIDs().of(pub))
}
