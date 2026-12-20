package volumio

// TransportError reports that Volumio could not be reached or did not
// confirm a command. Match it with errors.As(err, new(*TransportError)); a
// *ProviderPlaybackError also matches, as the Python subclass did.
type TransportError struct{ Message string }

func (e *TransportError) Error() string { return e.Message }

// ProviderPlaybackError is a TransportError carrying a provider's own reason
// (for example a TIDAL streaming-privilege failure) for the current attempt.
type ProviderPlaybackError struct{ TransportError }

// As lets errors.As(err, **TransportError) match a provider failure.
func (e *ProviderPlaybackError) As(target any) bool {
	if t, ok := target.(**TransportError); ok {
		*t = &e.TransportError
		return true
	}
	return false
}

func transportError(message string) error { return &TransportError{Message: message} }

func providerError(reason string) error {
	return &ProviderPlaybackError{TransportError{Message: reason}}
}
