package notesync

// NewICloud is a Cloud of any folder in iCloud Drive, for TestRealICloud.
func NewICloud(drive, name, caches string) Cloud { return newICloud(drive, name, caches) }
