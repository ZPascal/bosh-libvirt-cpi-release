package fakes

import "bosh-libvirt-cpi/driver"

type FakeRunner struct {
	ExecuteOutput string
	ExecuteStatus int
	ExecuteErr    error

	// ExecuteFunc, if set, is called for every Execute instead of returning the
	// static ExecuteOutput/ExecuteStatus/ExecuteErr fields. Useful for per-command
	// error injection in tests.
	ExecuteFunc func(path string, args ...string) (string, int, error)

	UploadErr  error
	UploadFunc func(srcDir, dstDir string) error

	PutContents map[string][]byte // keyed by path; populated by Put calls
	PutErr      error

	// GetResult, if non-nil, is returned for every Get call regardless of path.
	// If nil, Get returns whatever was last Put to the same path.
	GetResult []byte
	GetErr    error
	GetFunc   func(path string) ([]byte, error) // overrides the above when set
}

var _ driver.Runner = &FakeRunner{}

func (r *FakeRunner) Execute(path string, args ...string) (string, int, error) {
	if r.ExecuteFunc != nil {
		return r.ExecuteFunc(path, args...)
	}
	return r.ExecuteOutput, r.ExecuteStatus, r.ExecuteErr
}

func (r *FakeRunner) Upload(srcDir, dstDir string) error {
	if r.UploadFunc != nil {
		return r.UploadFunc(srcDir, dstDir)
	}
	return r.UploadErr
}

func (r *FakeRunner) Put(path string, contents []byte) error {
	if r.PutContents == nil {
		r.PutContents = make(map[string][]byte)
	}
	r.PutContents[path] = contents
	return r.PutErr
}

func (r *FakeRunner) Get(path string) ([]byte, error) {
	if r.GetFunc != nil {
		return r.GetFunc(path)
	}
	if r.GetResult != nil {
		return r.GetResult, r.GetErr
	}
	if r.PutContents != nil {
		if data, ok := r.PutContents[path]; ok {
			return data, r.GetErr
		}
	}
	return nil, r.GetErr
}
