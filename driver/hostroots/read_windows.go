package hostroots

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	autoUpdateKey   = `SOFTWARE\Microsoft\SystemCertificates\AuthRoot\AutoUpdate`
	rootPolicyKey   = `SOFTWARE\Policies\Microsoft\SystemCertificates\AuthRoot`
	certutilTimeout = 2 * time.Minute
)

var procCertProperty = windows.NewLazySystemDLL("crypt32.dll").
	NewProc("CertGetCertificateContextProperty")

func read(cacheDir string, unchecked Unchecked, now time.Time) (*Roots, error) {
	h, err := readWinHost()
	if err != nil {
		return nil, err
	}
	return h.roots(cacheDir, unchecked, now)
}

func readWinHost() (*winHost, error) {
	h := &winHost{disallowedHashes: disallowedHashes, fullList: downloadFullList}
	var err error
	if h.store, err = systemStore("ROOT"); err != nil {
		return nil, err
	}
	if h.disallowed, err = systemStore("Disallowed"); err != nil {
		return nil, err
	}
	if h.authRoot, err = registryList("EncodedCtl"); err != nil {
		return nil, err
	}
	if h.disallowedList, err = registryList("DisallowedCertEncodedCtl"); err != nil {
		return nil, err
	}
	h.updatesOff, err = updatesTurnedOff()
	return h, err
}

// registryList reads one of Windows' lists; nil when Windows has none.
func registryList(name string) ([]byte, error) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, autoUpdateKey, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf(`HKLM\%s: %w`, autoUpdateKey, err)
	}
	defer k.Close()
	data, _, err := k.GetBinaryValue(name)
	if errors.Is(err, registry.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf(`HKLM\%s, %s: %w`, autoUpdateKey, name, err)
	}
	return data, nil
}

func updatesTurnedOff() (bool, error) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, rootPolicyKey, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf(`HKLM\%s: %w`, rootPolicyKey, err)
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("DisableRootAutoUpdate")
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf(`HKLM\%s, DisableRootAutoUpdate: %w`, rootPolicyKey, err)
	}
	return v != 0, nil
}

// systemStore reads the current user's view of a system store, which
// includes the machine's.
func systemStore(name string) ([]winCert, error) {
	return storeCerts(windows.CERT_STORE_PROV_SYSTEM_W,
		windows.CERT_SYSTEM_STORE_CURRENT_USER, name)
}

func storeCerts(provider uintptr, flags uint32, name string) ([]winCert, error) {
	para, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	store, err := windows.CertOpenStore(provider,
		windows.X509_ASN_ENCODING|windows.PKCS_7_ASN_ENCODING, 0,
		flags|windows.CERT_STORE_READONLY_FLAG, uintptr(unsafe.Pointer(para)))
	if err != nil {
		return nil, fmt.Errorf("opening the certificate store %s: %w", name, err)
	}
	defer func() { _ = windows.CertCloseStore(store, 0) }()
	var certs []winCert
	var c *windows.CertContext
	for {
		// The call frees the context it is given.
		if c, err = windows.CertEnumCertificatesInStore(store, c); c == nil {
			atEnd := errors.Is(err, windows.Errno(windows.CRYPT_E_NOT_FOUND)) ||
				errors.Is(err, windows.ERROR_NO_MORE_FILES)
			if err == nil || atEnd {
				return certs, nil
			}
			return nil, fmt.Errorf("reading the certificate store %s: %w", name, err)
		}
		cert := winCert{der: bytes.Clone(unsafe.Slice(c.EncodedCert, c.Length)),
			props: props{}}
		for _, id := range limitProps {
			value, ok, err := property(c, id)
			if err != nil {
				value = nil // there, and not readable
			}
			if ok {
				cert.props[id] = value
			}
		}
		certs = append(certs, cert)
	}
}

// property reads one property of a certificate, and reports whether it has
// it.
func property(c *windows.CertContext, id int) ([]byte, bool, error) {
	var n uint32
	ok, _, err := procCertProperty.Call(uintptr(unsafe.Pointer(c)), uintptr(id), 0,
		uintptr(unsafe.Pointer(&n)))
	if ok == 0 {
		if errors.Is(err, windows.Errno(windows.CRYPT_E_NOT_FOUND)) {
			return nil, false, nil
		}
		return nil, true, err
	}
	if n == 0 {
		return nil, true, nil
	}
	value := make([]byte, n)
	ok, _, err = procCertProperty.Call(uintptr(unsafe.Pointer(c)), uintptr(id),
		uintptr(unsafe.Pointer(&value[0])), uintptr(unsafe.Pointer(&n)))
	if ok == 0 {
		return nil, true, err
	}
	return value[:n], true, nil
}

// disallowedHashes are the hashes Windows' list of disallowed certificates can
// name der by.
func disallowedHashes(der []byte) ([][]byte, error) {
	c, err := windows.CertCreateCertificateContext(windows.X509_ASN_ENCODING, &der[0],
		uint32(len(der)))
	if err != nil {
		return nil, err
	}
	defer func() { _ = windows.CertFreeCertificateContext(c) }()
	var sums [][]byte
	for _, id := range disallowedProps {
		value, ok, err := property(c, id)
		if err == nil && (!ok || len(value) == 0) {
			err = errors.New("there is none")
		}
		if err != nil {
			return nil, fmt.Errorf("its hash (property %d): %w", id, err)
		}
		sums = append(sums, value)
	}
	return sums, nil
}

// downloadFullList has certutil write every root of Windows Update's list to
// a file, which needs no administrator's rights, and reads the certificates.
func downloadFullList() ([][]byte, error) {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "warden-roots-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "roots.sst")
	ctx, cancel := context.WithTimeout(context.Background(), certutilTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, filepath.Join(system, "certutil.exe"),
		"-generateSSTFromWU", file).CombinedOutput()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("certutil did not finish in %s", certutilTimeout)
	}
	if err != nil {
		return nil, fmt.Errorf("certutil: %w: %.300q", err, bytes.TrimSpace(out))
	}
	certs, err := storeCerts(windows.CERT_STORE_PROV_FILENAME_W, 0, file)
	if err != nil {
		return nil, err
	}
	// The file gives each certificate the properties of the list certutil has
	// just downloaded. They are not kept: Windows goes by the copy of that list
	// in its registry, which every build reads again.
	ders := make([][]byte, len(certs))
	for i, c := range certs {
		ders[i] = c.der
	}
	return ders, nil
}
