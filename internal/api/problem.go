package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
)

// Code names what went wrong. It is stable, and the interface translates it.
type Code string

// codeRefused stands for every status without a code of its own.
const (
	codeAlreadyHeld        Code = "access.already_held"
	codeAlreadyRequested   Code = "access.already_requested"
	codeExcluded           Code = "access.excluded"
	codeNobodyDecides      Code = "access.nobody_decides"
	codeNotRequestable     Code = "access.not_requestable"
	codeOver               Code = "access.over"
	codeRequestClosed      Code = "access.request_closed"
	codeSelfApproval       Code = "access.self_approval"
	codeStepDecided        Code = "access.step_decided"
	codeApplicationChanged Code = "application.changed"
	codeKeyTaken           Code = "application.key_taken"
	codeEntityIDTaken      Code = "application.entity_id_taken"
	codeExclusionExists    Code = "application.exclusion_exists"
	codeNotReady           Code = "application.not_ready"
	codeAccountMissing     Code = "person.account_missing"
	codeEmailTaken         Code = "person.email_taken"
	codeManagerCircle      Code = "person.manager_circle"
	codeNotActive          Code = "person.not_active"
	codeNotInvited         Code = "person.not_invited"
	codeLeft               Code = "person.left"
	codeOwnAccount         Code = "person.own_account"
	codeLastAdministrator  Code = "person.last_administrator"
	codeOwnRole            Code = "person.own_role"
	codePersonChanged      Code = "person.changed"
	codeUsernameTaken      Code = "person.username_taken"
	codeReviewDecided      Code = "review.decided"
	codeNothingToReview    Code = "review.nothing"
	codeReviewOpen         Code = "review.open"
	codeMailMissing        Code = "mail.missing"
	codeEngineMissing      Code = "sign_in.unavailable"
	codeForeignOrigin      Code = "request.foreign_origin"
	codeNotAllowed         Code = "request.not_allowed"
	codeInvalid            Code = "request.invalid"
	codeMalformed          Code = "request.malformed"
	codeNotFound           Code = "request.not_found"
	codeRefused            Code = "request.refused"
	codeTimeout            Code = "request.timeout"
	codeTooLarge           Code = "request.too_large"
	codeTooMany            Code = "request.too_many"
	codeUnsupportedType    Code = "request.unsupported_type"
	codeServerFailed       Code = "server.failed"
	codeOtherPerson        Code = "session.other_person"
	codeTaskClosed         Code = "task.closed"
	codeNotFresh           Code = "session.not_fresh"
	codeSessionMissing     Code = "session.missing"
)

// Every code with its status. The order is the one in the description of the API.
var codes = []struct {
	code   Code
	status int
}{
	{codeAlreadyHeld, http.StatusConflict},
	{codeAlreadyRequested, http.StatusConflict},
	{codeExcluded, http.StatusConflict},
	{codeNobodyDecides, http.StatusConflict},
	{codeNotRequestable, http.StatusConflict},
	{codeOver, http.StatusConflict},
	{codeRequestClosed, http.StatusConflict},
	{codeSelfApproval, http.StatusForbidden},
	{codeStepDecided, http.StatusConflict},
	{codeApplicationChanged, http.StatusConflict},
	{codeKeyTaken, http.StatusConflict},
	{codeEntityIDTaken, http.StatusConflict},
	{codeExclusionExists, http.StatusConflict},
	{codeNotReady, http.StatusConflict},
	{codeReviewDecided, http.StatusConflict},
	{codeNothingToReview, http.StatusConflict},
	{codeReviewOpen, http.StatusConflict},
	{codeTaskClosed, http.StatusConflict},
	{codeMailMissing, http.StatusConflict},
	{codePersonChanged, http.StatusConflict},
	{codeAccountMissing, http.StatusConflict},
	{codeEmailTaken, http.StatusConflict},
	{codeManagerCircle, http.StatusConflict},
	{codeNotActive, http.StatusConflict},
	{codeNotInvited, http.StatusConflict},
	{codeLeft, http.StatusConflict},
	{codeOwnAccount, http.StatusConflict},
	{codeLastAdministrator, http.StatusConflict},
	{codeOwnRole, http.StatusConflict},
	{codeOtherPerson, http.StatusConflict},
	{codeUsernameTaken, http.StatusConflict},
	{codeForeignOrigin, http.StatusForbidden},
	{codeInvalid, http.StatusUnprocessableEntity},
	{codeMalformed, http.StatusBadRequest},
	{codeNotAllowed, http.StatusForbidden},
	{codeNotFound, http.StatusNotFound},
	{codeRefused, http.StatusBadRequest},
	{codeTimeout, http.StatusRequestTimeout},
	{codeTooLarge, http.StatusRequestEntityTooLarge},
	{codeTooMany, http.StatusTooManyRequests},
	{codeUnsupportedType, http.StatusUnsupportedMediaType},
	{codeServerFailed, http.StatusInternalServerError},
	{codeNotFresh, http.StatusForbidden},
	{codeSessionMissing, http.StatusUnauthorized},
	{codeEngineMissing, http.StatusServiceUnavailable},
}

// Schema lists the codes in the description of the API, so that the client knows them all.
func (Code) Schema(huma.Registry) *huma.Schema {
	schema := &huma.Schema{Type: huma.TypeString, Description: "What went wrong. Stable, for programs."}
	for _, c := range codes {
		schema.Enum = append(schema.Enum, string(c.code))
	}
	return schema
}

// Problem is the answer to every request that fails, in the form of RFC 9457.
// It contains no sentence for people: the interface has one for each code.
type Problem struct {
	Status int          `json:"status" doc:"HTTP status"`
	Title  string       `json:"title" doc:"Name of the HTTP status"`
	Code   Code         `json:"code"`
	Errors []InputError `json:"errors,omitempty" nullable:"false" doc:"The parts of the request that are wrong"`

	// Only for the log.
	cause error
}

// InputError names a wrong part of a request. The value is left out, because it may be a secret.
type InputError struct {
	Location string `json:"location" doc:"For example body.reason or query.limit"`
}

// Error makes a Problem an error that a handler can return.
func (p *Problem) Error() string {
	if p.cause != nil {
		return string(p.Code) + ": " + p.cause.Error()
	}
	return string(p.Code)
}

// GetStatus is called by Huma.
func (p *Problem) GetStatus() int { return p.Status }

// ContentType is called by Huma.
func (p *Problem) ContentType(string) string { return problemType }

const problemType = "application/problem+json"

// fail returns the problem for a code.
func fail(code Code) *Problem {
	for _, c := range codes {
		if c.code == code {
			return newProblem(c.status, code)
		}
	}
	// A code that is missing from the list is a mistake of ours, and a test finds it.
	return newProblem(http.StatusInternalServerError, codeServerFailed)
}

func newProblem(status int, code Code) *Problem {
	return &Problem{Status: status, Title: http.StatusText(status), Code: code}
}

func (p *Problem) write(w http.ResponseWriter) {
	w.Header().Set("Content-Type", problemType)
	w.WriteHeader(p.Status)
	_ = json.NewEncoder(w).Encode(p)
}

// Huma can be adapted through variables only. It creates its errors through the first two. Its own form would send internal messages and wrong values back.
func init() {
	huma.NewError = func(status int, message string, errs ...error) huma.StatusError {
		return translate(status, message, errs)
	}
	// Huma uses this one for errors that no handler of ours sees, so they are logged here.
	huma.NewErrorWithContext = func(ctx huma.Context, status int, message string, errs ...error) huma.StatusError {
		p := translate(status, message, errs)
		if logger, ok := ctx.Context().Value(loggerKey{}).(*slog.Logger); ok && p.cause != nil {
			logger.Error("request failed", "operation", ctx.Operation().OperationID, "error", p)
		}
		return p
	}
	// "TEXT" is not "text".
	huma.ValidateStrictCasing = true
}

// translate answers with the status and the location of an error of Huma, and nothing else.
func translate(status int, message string, errs []error) *Problem {
	p := newProblem(status, codeRefused)
	switch {
	case status >= http.StatusInternalServerError:
		p.Code = codeServerFailed
		p.cause = errors.Join(append([]error{errors.New(message)}, errs...)...)
		return p
	case status == http.StatusBadRequest:
		p.Code = codeMalformed
	case status == http.StatusNotFound:
		p.Code = codeNotFound
	case status == http.StatusRequestTimeout:
		p.Code = codeTimeout
	case status == http.StatusRequestEntityTooLarge:
		p.Code = codeTooLarge
	case status == http.StatusUnsupportedMediaType:
		p.Code = codeUnsupportedType
	case status == http.StatusUnprocessableEntity:
		p.Code = codeInvalid
	}
	for _, err := range errs {
		if detailer, ok := err.(huma.ErrorDetailer); ok {
			p.Errors = append(p.Errors, InputError{Location: detailer.ErrorDetail().Location})
		}
	}
	return p
}
