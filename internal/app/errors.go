package app

// Errors lists every sentinel error the facade exports. An interface
// that turns errors into stable codes (the GUI's API) tests its table
// against this list, so a new sentinel cannot go without a code.
var Errors = []error{
	ErrLocked,
	ErrUnsaved,
	ErrChangedOnDisk,
	ErrTagsChanged,
	ErrNotAdoptable,
	ErrNotRestorable,
	ErrVendored,
	ErrDigestChanged,
	ErrUnknownReview,
	ErrUnknownUpdate,
	ErrUnknownRevision,
	ErrStaleUpdate,
	ErrUpdateBlocked,
	ErrPlanChanged,
	ErrNotImportable,
	ErrStaleImport,
}
