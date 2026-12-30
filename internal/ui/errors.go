package ui

import (
	"context"
	"errors"
	"net/http"

	"github.com/dboeter/dotcrate/internal/app"
)

// apiError is an error answer: its HTTP status, its stable code and the
// message to escape and show. jobID is set on "busy" while a job runs.
type apiError struct {
	status  int
	code    string
	message string
	jobID   string
}

func (e *apiError) Error() string { return e.message }

func badRequest(message string) *apiError {
	return &apiError{status: http.StatusBadRequest, code: CodeBadRequest, message: message}
}

func unknownID(what string) *apiError {
	return &apiError{status: http.StatusNotFound, code: CodeUnknownID, message: "no such " + what}
}

// errorRows is the error table of the design: which facade error gets
// which status and code. A test checks that every error of app.Errors
// has a row. An error with no row is "refused": a refusal, a git or
// vendir failure, an I/O error.
var errorRows = []struct {
	err    error
	status int
	code   string
}{
	{app.ErrLocked, http.StatusConflict, CodeLocked},
	{app.ErrUnsaved, http.StatusConflict, CodeUnsaved},
	{app.ErrChangedOnDisk, http.StatusConflict, CodeChangedOnDisk},
	{app.ErrTagsChanged, http.StatusConflict, CodeTagsChanged},
	{app.ErrDigestChanged, http.StatusConflict, CodeDigestChanged},
	{app.ErrUnknownReview, http.StatusNotFound, CodeUnknownID},
	{app.ErrUnknownUpdate, http.StatusNotFound, CodeUnknownID},
	{app.ErrUnknownRevision, http.StatusNotFound, CodeUnknownID},
	{app.ErrStaleUpdate, http.StatusConflict, CodeStaleUpdate},
	{app.ErrUpdateBlocked, http.StatusConflict, CodeUpdateBlocked},
	{app.ErrPlanChanged, http.StatusConflict, CodePlanChanged},
	{app.ErrVendored, http.StatusConflict, CodeVendored},
	{app.ErrNotAdoptable, http.StatusConflict, CodeNotAdoptable},
	{app.ErrNotRestorable, http.StatusConflict, CodeNotRestorable},
	// no page calls the import yet; a page that does may need its own codes
	{app.ErrNotImportable, http.StatusUnprocessableEntity, CodeRefused},
	{app.ErrStaleImport, http.StatusUnprocessableEntity, CodeRefused},
	{context.Canceled, http.StatusConflict, CodeCanceled},
}

// asAPIError turns any error into an error answer: one this package
// made passes through, a facade error gets its row, and the rest is
// "refused".
func asAPIError(err error) *apiError {
	var ae *apiError
	if errors.As(err, &ae) {
		return ae
	}
	for _, row := range errorRows {
		if errors.Is(err, row.err) {
			return &apiError{status: row.status, code: row.code, message: errorText(err)}
		}
	}
	return &apiError{status: http.StatusUnprocessableEntity, code: CodeRefused, message: errorText(err)}
}
