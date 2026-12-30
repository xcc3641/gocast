//go:build !darwin

package notesync

import "time"

// ICloud is the folder Gocast in iCloud Drive: there is none but on macOS.
func Folder() string { return "" }

func Pretend(string) Cloud { return noCloud{} }

func ICloud() Cloud { return noCloud{} }

type noCloud struct{}

func (noCloud) Open(bool) error                               { return ErrNoDrive }
func (noCloud) List(string) ([]Item, error)                   { return nil, ErrNoDrive }
func (noCloud) Read(string) ([]byte, time.Time, error)        { return nil, time.Time{}, ErrNoDrive }
func (noCloud) Write(string, []byte, time.Time, []byte) error { return ErrNoDrive }
func (noCloud) Remove(string, []byte) error                   { return ErrNoDrive }
func (noCloud) Fetch(string) error                            { return ErrNoDrive }
func (noCloud) Conflicts(string) ([]Version, error)           { return nil, ErrNoDrive }
func (noCloud) Settle(string) error                           { return ErrNoDrive }
func (noCloud) Account([]byte) ([]byte, bool)                 { return nil, true }
func (noCloud) Online() bool                                  { return false }
