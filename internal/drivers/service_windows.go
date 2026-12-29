package drivers

import (
	"errors"
	"fmt"

	"golang.org/x/sys/windows"
)

// serviceRegistered reports whether the service manager has a service called
// name, running or not. It asks with the rights a process that is not
// elevated has, and starts nothing. Access denied to the service is a
// registered one: the manager finds the name before it checks access.
func serviceRegistered(name string) (bool, error) {
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return false, fmt.Errorf("opening the service manager: %w", err)
	}
	defer func() { _ = windows.CloseServiceHandle(scm) }()
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return false, err
	}
	s, err := windows.OpenService(scm, p, windows.SERVICE_QUERY_STATUS)
	switch {
	case errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST):
		return false, nil
	case errors.Is(err, windows.ERROR_ACCESS_DENIED):
		return true, nil
	case err != nil:
		return false, err
	}
	_ = windows.CloseServiceHandle(s)
	return true, nil
}
