package ui

// The error codes of the API (docs/architecture/gui.md, Failure behaviour). A code is stable,
// so the page never parses a message. Codes lists every one. A test
// keeps the enum tag of ErrorResponse.Code equal to it, and the golden
// fixture "errors" shows every code, so tsc fails when the ErrorCode
// type of web/src/api/types.ts lacks one. Nothing fails when that type
// lists a code that Codes does not have.
const (
	CodeBusy          = "busy"            // a job is reserved or running
	CodeClosing       = "closing"         // the server is stopping
	CodeStale         = "stale"           // the request's revision is not the current one
	CodeApprovalOff   = "approval_off"    // dotcrate-ui was not started on a terminal
	CodeLocked        = "locked"          // app.ErrLocked
	CodeUnsaved       = "unsaved"         // app.ErrUnsaved
	CodeChangedOnDisk = "changed_on_disk" // app.ErrChangedOnDisk
	CodeTagsChanged   = "tags_changed"    // app.ErrTagsChanged
	CodeDigestChanged = "digest_changed"  // app.ErrDigestChanged
	CodeUnknownID     = "unknown_id"      // app.ErrUnknownReview, an unknown browse or job ID
	CodeVendored      = "vendored"        // app.ErrVendored
	CodeNotAdoptable  = "not_adoptable"   // app.ErrNotAdoptable
	CodeNotRestorable = "not_restorable"  // app.ErrNotRestorable
	CodeStaleUpdate   = "stale_update"    // app.ErrStaleUpdate
	CodeUpdateBlocked = "update_blocked"  // app.ErrUpdateBlocked
	CodePlanChanged   = "plan_changed"    // app.ErrPlanChanged
	CodeCanceled      = "canceled"        // a job's context was cancelled
	CodeRefused       = "refused"         // any other error the facade returns
	CodeBadRequest    = "bad_request"     // a bad body, query parameter or ref
	CodeInternal      = "internal"        // an error or a panic in this package
)

// Codes lists every error code, in the order of the design's table.
var Codes = []string{
	CodeBusy, CodeClosing, CodeStale, CodeApprovalOff, CodeLocked, CodeUnsaved,
	CodeChangedOnDisk, CodeTagsChanged, CodeDigestChanged, CodeUnknownID, CodeVendored,
	CodeNotAdoptable, CodeNotRestorable, CodeStaleUpdate, CodeUpdateBlocked,
	CodePlanChanged, CodeCanceled, CodeRefused,
	CodeBadRequest, CodeInternal,
}

// The job kinds: one finished job of each kind is kept.
const (
	KindRun     = "run"
	KindAdd     = "add"
	KindBrowse  = "browse"
	KindVet     = "vet"
	KindUpdates = "updates" // a check for updates
)

// VerbApplyUpdate is the verb of the run job that applies a staged update.
const VerbApplyUpdate = "apply-update"
