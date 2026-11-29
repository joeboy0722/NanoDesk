package main

import (
	"bytes"
	"encoding/pem"
	"encoding/xml"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
	"kvm/core/appprofile"
)

func appElevationManifest(t *testing.T, path string) []byte {
	t.Helper()
	module, err := windows.LoadLibraryEx(path, 0, windows.LOAD_LIBRARY_AS_DATAFILE)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.FreeLibrary(module)
	resource, err := windows.FindResource(module, windows.ResourceID(1), windows.ResourceID(24))
	if err != nil {
		t.Fatal("APP elevation manifest missing:", err)
	}
	data, err := windows.LoadResourceData(module, resource)
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Execution struct {
			Level    string `xml:"level,attr"`
			UIAccess string `xml:"uiAccess,attr"`
		} `xml:"trustInfo>security>requestedPrivileges>requestedExecutionLevel"`
	}
	if err := xml.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Execution.Level != "requireAdministrator" || manifest.Execution.UIAccess != "false" {
		t.Fatalf("unexpected APP elevation: %+v", manifest.Execution)
	}
	return bytes.Clone(data)
}

func TestConfiguredAppExport(t *testing.T) {
	template := os.Getenv("NANODESK_TEST_APP_TEMPLATE")
	if template == "" {
		t.Skip("set NANODESK_TEST_APP_TEMPLATE to a built APP")
	}
	manifest := appElevationManifest(t, template)
	server := httptest.NewTLSServer(nil)
	defer server.Close()
	dir := t.TempDir()
	ca := filepath.Join(dir, "public.crt")
	b := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	if err := os.WriteFile(ca, b, 0600); err != nil {
		t.Fatal(err)
	}
	s := serverSettings{Host: "127.0.0.1", HTTPSPort: 8443, Certificate: ca, CAFile: ca, PrivateKey: filepath.Join(dir, "private.key"), Database: filepath.Join(dir, "ids.db")}
	destination := filepath.Join(dir, "ready.exe")
	if err := exportConfiguredApp(s, template, destination); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(manifest, appElevationManifest(t, destination)) {
		t.Fatal("configured APP changed elevation manifest")
	}
	p, err := appprofile.Read(destination)
	if err != nil || p == nil || p.Server != s.appURL() || p.CAPEM != string(b) {
		t.Fatal("export mismatch", p, err)
	}
	standard, err := appprofile.Read(template)
	if err != nil || standard != nil {
		t.Fatal("standard template modified", err)
	}
	for _, path := range []string{s.Certificate, s.PrivateKey, s.Database, template} {
		if exportConfiguredApp(s, template, path) == nil {
			t.Fatal("protected path overwritten", path)
		}
	}
	s.Host = "wrong.example"
	if exportConfiguredApp(s, template, destination) == nil {
		t.Fatal("certificate hostname mismatch accepted")
	}
	p, err = appprofile.Read(destination)
	if err != nil || p.Server != "https://127.0.0.1:8443" {
		t.Fatal("failed export changed existing destination")
	}
}
