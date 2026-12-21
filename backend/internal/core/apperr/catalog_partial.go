package apperr

type CatalogSourceBlockedError struct{}

func (*CatalogSourceBlockedError) Error() string { return "Collector source challenge blocks capture" }

// CatalogPartialError permits independent work after a source or storage failure.
// Persistence, configuration and admission errors must not use this type.
type CatalogPartialError struct{ Err error }

func (e *CatalogPartialError) Error() string { return e.Err.Error() }
func (e *CatalogPartialError) Unwrap() error { return e.Err }

// IsCatalogPartial requires every joined failure to permit further work.
func IsCatalogPartial(err error) bool {
	switch e := err.(type) {
	case *CatalogPartialError:
		return true
	case interface{ Unwrap() []error }:
		children := e.Unwrap()
		if len(children) == 0 {
			return false
		}
		for _, child := range children {
			if !IsCatalogPartial(child) {
				return false
			}
		}
		return true
	case interface{ Unwrap() error }:
		return IsCatalogPartial(e.Unwrap())
	default:
		return false
	}
}
