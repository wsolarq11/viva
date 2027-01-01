package app

// SetProgressIndeterminate reports work whose completion fraction is not yet
// known. SetProgress(0..1) replaces it with a normal progress bar and
// SetProgress(-1) removes it. Windows supports this native taskbar state; a
// host without it returns ErrUnsupported without changing its progress.
// Like SetProgress, call it from the application's event-loop thread.
func (application *Application) SetProgressIndeterminate() error {
	if application == nil || application.host == nil {
		return ErrUnsupported
	}
	host, ok := application.host.(interface{ SetProgressIndeterminate() error })
	if !ok {
		return ErrUnsupported
	}
	return host.SetProgressIndeterminate()
}
