package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/seletz/odoo-work-cli/internal/apperr"
	"github.com/seletz/odoo-work-cli/internal/config"
	"github.com/seletz/odoo-work-cli/internal/manual"
	"github.com/seletz/odoo-work-cli/internal/mcp"
	"github.com/seletz/odoo-work-cli/internal/odoo"
	"github.com/seletz/odoo-work-cli/internal/version"
	"github.com/spf13/cobra"
)

// MCPServerName is the name of the server in initialize and in the client
// configuration printed by `mcp print`.
const MCPServerName = "odoo-work-cli"

// mcpInstructions is what a client shows the model about the server: a
// short version of the `llm --skill` guide.
const mcpInstructions = `Odoo 17 timesheets (project/task bookings) and attendance (clock in/out) of the current user. ` +
	`Every tool runs the odoo-work-cli command of the same name with --json and returns its JSON unchanged; ` +
	`the JSON fields are those of the CLI (see odoo-work-cli llm --skill). ` +
	`Look IDs up, never guess them: projects (search) and tasks for project and task IDs, entries for entry IDs, clock_list for attendance IDs. ` +
	`entries_add, entries_update and tasks also take project and task by name: an ID, a configured alias or a part of the name. The written entry says in resolved_by how each was resolved (id, alias, exact, substring). ` +
	`Before you book, propose with entries_add dry_run=true (it resolves project and task and lists duplicates without writing), show the user, then call entries_add without dry_run; for several entries (a whole day) use entries_add_batch the same way, and entries_import for the working time of total-recall. ` +
	`Check state before writing (day or entries with date, clock_list) and ask the user before every tool that writes, above all entries_update, entries_delete and clock_edit, which overwrite or remove data. ` +
	`A failed call is a tool result with isError true and {"error":{"kind":…,"message":…}}: branch on kind. ` +
	`validation: fix the arguments; not_found: look the ID or name up again; ambiguous: the name matches several candidates (id, name, company in error.candidates), ask the user which one and pass its ID; conflict: re-read the state (clock_status, clock_list) and decide; ` +
	`secrets_locked: stop and ask the user to unlock 1Password (doctor shows which secrets are missing, without values); auth, config, access_denied: ask the user; network: retry once. Never retry a write in a loop. ` +
	`Results over 32 KiB come in pages: the second content item has next.cursor; pass it as cursor with the same other arguments.`

// pagingNote ends the description of every list tool.
const pagingNote = " A result over 32 KiB comes in pages: page and next are in the second content block; pass next.cursor as cursor, with the same other arguments, for the next page."

var (
	pCursor = mcp.Param{Name: "cursor", Type: "string", Server: true,
		Description: "next.cursor from the second content block of the previous page of the same call; omit for the first page"}
	pWeek  = mcp.Param{Name: "week", Type: "string", Description: "ISO week, e.g. 2026-W10 (default: the current week)"}
	pHours = mcp.Param{Name: "hours", Type: "string", Number: true, Description: "hours worked: a number (2.5) or H:MM (\"2:30\")"}
	// A reference may be given as a number: an ID.
	pProjectRef = mcp.Param{Name: "project", Type: "string", Number: true, Description: "the project by ID, configured alias (wins over a name) or a part of its name (one match); instead of project_id"}
	pTaskRef    = mcp.Param{Name: "task", Type: "string", Number: true, Description: "the task by ID, configured alias or a part of its name, matched within the project; instead of task_id"}
	pDry        = mcp.Param{Name: "dry_run", Type: "boolean", Description: "resolve and validate, print the entry that would be written and its duplicates, write nothing"}
	pAt         = mcp.Param{Name: "at", Type: "string", Description: "a past time (HH:MM or YYYY-MM-DD HH:MM) instead of now; needs attendance officer rights"}
	pIfUnbooked = mcp.Param{Name: "if_unbooked", Type: "boolean", Description: "all or nothing: if any day already has entries, write nothing and fail (validation) naming those days with their booked hours, one detail per day; with dry_run it fails the same way"}
)

// mcpTools is the tool interface of `odoo-work-cli mcp`: each tool is one
// command with a fixed set of flags. Names and arguments only grow within
// a major version; an argument is named like its flag with _ for -.
func mcpTools() []mcp.Tool {
	read := func(t mcp.Tool) mcp.Tool {
		t.ReadOnly, t.Idempotent = true, true
		t.FixedFlags = []string{"--json"}
		return t
	}
	write := func(t mcp.Tool) mcp.Tool {
		t.FixedFlags = []string{"--json"}
		return t
	}
	return []mcp.Tool{
		read(mcp.Tool{Name: "whoami", Title: "Current Odoo user", Command: []string{"whoami"},
			Description: "The Odoo user the server acts as: id, name, login, email, company, and its employee records (used: attendance acts on it; web_controller: Odoo's attendance button does; pinned: [attendance] in the config pins it; last_attendance: its newest record) with a warning when they are ambiguous. Same JSON as `odoo-work-cli whoami --json`."}),
		read(mcp.Tool{Name: "doctor", Title: "Secrets check", Command: []string{"doctor"},
			Description: "Which secrets are resolvable and from where (env, op, config), without connecting to Odoo and without values; ready.api (every Odoo tool) and ready.web (clock_in/clock_out without at). " +
				"Call it before a series of writes: if a group is not ready because 1Password is locked (op.state locked), ask the user to unlock once. Same JSON as `odoo-work-cli doctor --json`.",
			Params: []mcp.Param{{Name: "require", Type: "string", Description: "api or web: fail with secrets_locked or config instead of reporting when that group is not ready"}}}),
		read(mcp.Tool{Name: "projects", Title: "List projects", Command: []string{"projects"}, Units: []string{""},
			Description: "Projects (with the configured filters), with id, name, customer, company, stage. Use search to find the project ID to book on. Same JSON as `odoo-work-cli projects --json`." + pagingNote,
			Params: []mcp.Param{pCursor,
				{Name: "search", Type: "string", Description: "only projects whose name or customer contains this text (case-insensitive)"}}}),
		read(mcp.Tool{Name: "tasks", Title: "List tasks", Command: []string{"tasks"}, Units: []string{""},
			Description: "Tasks with id, name, project_id, project, stage; of one project with project_id. Same JSON as `odoo-work-cli tasks --json`." + pagingNote,
			Params: []mcp.Param{pCursor,
				{Name: "project_id", Type: "integer", Positional: true, Description: "only tasks of this project"},
				pProjectRef,
				{Name: "search", Type: "string", Description: "only tasks whose name contains this text (case-insensitive)"}}}),
		read(mcp.Tool{Name: "entries", Title: "List timesheet entries", Command: []string{"entries"}, Units: []string{""},
			Narrow:      "a single date instead of a week, or a project, task or status filter",
			Description: "The user's timesheet entries of one week (default: the current one) or one date, with id, date, project, task, description, hours, status. Same JSON as `odoo-work-cli entries --json`." + pagingNote,
			Params: []mcp.Param{pCursor, pWeek,
				{Name: "date", Type: "string", Description: "one day, YYYY-MM-DD (overrides week)"},
				{Name: "project", Type: "string", Number: true, Description: "only entries whose project name contains this text (case-insensitive); a number is a project ID, a configured alias stands for its IDs"},
				{Name: "task", Type: "string", Number: true, Description: "only entries whose task name contains this text (case-insensitive); a number is a task ID, a configured alias stands for its task"},
				{Name: "status", Type: "string", Description: "only entries with this validation status, e.g. draft or validated"}}}),
		read(mcp.Tool{Name: "timesheets", Title: "Weekly timesheet", Command: []string{"timesheets"}, Units: []string{""},
			Description: "All timesheet entries of one ISO week (default: the current one). Same JSON as `odoo-work-cli timesheets --json`." + pagingNote,
			Params:      []mcp.Param{pCursor, pWeek}}),
		read(mcp.Tool{Name: "clock_status", Title: "Attendance status", Command: []string{"clock", "status"},
			Description: "Whether the user is clocked in, since when, and today's attendance periods and total; warning names another employee of the user with more recent attendance and the [attendance] setting that pins it. Same JSON as `odoo-work-cli clock status --json`."}),
		read(mcp.Tool{Name: "clock_list", Title: "List attendance records", Command: []string{"clock", "list"}, Units: []string{""},
			Description: "Attendance records of one day (default today) or one ISO week, with id, check_in, check_out, running, worked_hours. Same JSON as `odoo-work-cli clock list --json`." + pagingNote,
			Params: []mcp.Param{pCursor,
				{Name: "date", Type: "string", Description: "the day, YYYY-MM-DD (default today); not together with week"},
				{Name: "week", Type: "string", Description: "an ISO week, e.g. 2026-W10; not together with date"}}}),
		read(mcp.Tool{Name: "day", Title: "Day summary", Command: []string{"day"}, Units: []string{"", "days", "groups"},
			Narrow:      "a single date, a shorter range or skip_empty",
			Description: "One day (default today) in one call: attendance periods, timesheet entries grouped by project and task, attended_hours, booked_hours, unbooked_hours (attended minus booked) and overbooked (true when that is negative). Check it before and after booking. With since or week: an array with one such object per day, to find forgotten days and double bookings; with totals: {days, total}. Same JSON as `odoo-work-cli day --json`." + pagingNote,
			Params: []mcp.Param{pCursor,
				{Name: "date", Type: "string", Description: "the day, YYYY-MM-DD (default today); not together with since, until or week"},
				{Name: "since", Type: "string", Description: "first day of a range, YYYY-MM-DD; the result is then an array of days"},
				{Name: "until", Type: "string", Description: "last day of the range, YYYY-MM-DD (default today); needs since; at most 366 days"},
				{Name: "week", Type: "string", Description: "an ISO week, e.g. 2026-W10, as a range from Monday to Sunday; not together with date, since or until"},
				{Name: "totals", Type: "boolean", Description: "needs since or week: return {days, total}, with the summed attended, booked and unbooked time in total"},
				{Name: "skip_empty", Type: "boolean", Description: "needs since or week: leave out days without periods and entries"}}}),

		write(mcp.Tool{Name: "entries_add", Title: "Book a timesheet entry", Command: []string{"entries", "add"},
			Description: "Create a timesheet entry and return it. Name the project (project or project_id) and, optionally, its task (task or task_id); resolved_by in the result says how each was resolved, and a configured alias wins over an exact name. With dry_run=true nothing is written: the entry that would be created comes back with dry_run true and the duplicates (same day, project, task and description). Propose with dry_run first. Same JSON as `odoo-work-cli entries add --json`.",
			Params: []mcp.Param{
				{Name: "project_id", Type: "integer", Description: "project ID (from projects)"},
				pProjectRef,
				{Name: "task_id", Type: "integer", Description: "task ID of that project (from tasks)"},
				pTaskRef,
				{Name: "date", Type: "string", Description: "YYYY-MM-DD (default today)"},
				withRequired(pHours),
				{Name: "description", Type: "string", Required: true, Description: "what was done"},
				pDry}}),
		write(mcp.Tool{Name: "entries_add_batch", Title: "Book several timesheet entries", Command: []string{"entries", "add"}, Destructive: true,
			Description: "Create several timesheet entries in one call, e.g. a whole day, and return them in line order. Every line is validated and resolved before the first write; " +
				"a line names project and task by ID (project_id, task_id) or like entries_add by name, alias or ID (project, task), resolved once for the whole call. " +
				"All invalid lines come in one validation error with details per line (kind validation, not_found, or ambiguous with candidates), and nothing is written. With dry_run=true nothing is written: an object comes back with entries " +
				"(the proposals with their line, resolved_by and duplicates: existing entries or {\"line\": N} for another line of the call) and days (hours of the call, already booked, attended, unbooked after it, per day). " +
				"Propose with dry_run first. If a write fails midway the error details name the entries already created; all_or_nothing deletes them again. Same JSON as `odoo-work-cli entries add --entries JSON --json`. The dry run also has days[].already_booked and warnings (already_booked: the day has entries, which the batch adds to, even when no duplicate is listed): show them to the user, because the result of a write does not carry them. With if_unbooked nothing is written when any day already has entries.",
			Params: []mcp.Param{
				{Name: "entries", Type: "array", Required: true, Items: batchLineSchema,
					Description: "the entries, one object per entry: date, project (name, alias or ID) or project_id, task or task_id (optional), hours, description"},
				{Name: "all_or_nothing", Type: "boolean", Description: "when a write fails, delete the entries this call created"},
				pIfUnbooked,
				pDry}}),
		write(mcp.Tool{Name: "entries_import", Title: "Book the working time of total-recall", Command: []string{"entries", "import"}, Destructive: true,
			Description: "Book the working time estimated by total-recall: one entry per day and category of its worktime JSON, with project and task from the [[mapping]] of the configuration (by ID, or by name or alias, resolved like entries_add_batch: a mapping that matches no or several projects or tasks fails per line), the description (a template with {text}, {category}, {projects}, {refs} and optional [sections]: the mapping's description, else description_template, else the category text; cut after 500 characters with a description_truncated warning) and the rounded hours. " +
				"A mapping's category is the exact name or a glob (* and ?); the exact name wins, and a category matched by several globs is a validation error naming them. A mapping with skip = true does not book its categories. A category without a mapping is a validation error naming all of them: ask the user, never map by guessing. With dry_run=true nothing is written: the proposals come back, each with dry_run true and its duplicates. " +
				"Propose with dry_run first. The estimate lacks meetings: book those with entries_add_batch. Writes behave like entries_add_batch (all_or_nothing). The result is an object with dry_run, entries, days, warnings, skipped and uncategorized (entries, days and warnings as of entries_add_batch; days is [] after a write); skipped lists the time (day, category, hours) that is deliberately not booked: show it to the user; uncategorized is a warning about time of projects without a category rule in total-recall (day, project, category, hours, text, line; line null: not booked): show it to the user before writing. Same JSON as `odoo-work-cli entries import --json`.",
			Params: []mcp.Param{
				{Name: "worktime", Type: "string", Required: true, Description: "path of a file with the output of `total-recall stats --worktime --json` (not \"-\")"},
				{Name: "date", Type: "string", Description: "import only this day of the file, YYYY-MM-DD (default: every day in it)"},
				{Name: "description_template", Type: "string", Description: "description template of the entries whose [[mapping]] has no description (a mapping's description wins; default {text}), with {text}, {category}, {projects} and {refs}; text in [brackets] is dropped when a placeholder inside is empty; [[ and ]] are literal brackets"},
				{Name: "all_or_nothing", Type: "boolean", Description: "when a write fails, delete the entries this call created"},
				pIfUnbooked,
				pDry}}),
		write(mcp.Tool{Name: "entries_update", Title: "Change a timesheet entry", Command: []string{"entries", "update"}, Destructive: true, Idempotent: true,
			Description: "Overwrite the given fields of a timesheet entry and return it; fields not given stay. With dry_run=true nothing is written: the merged entry comes back with dry_run true. Same JSON as `odoo-work-cli entries update --json`.",
			Params: []mcp.Param{
				{Name: "id", Type: "integer", Required: true, Positional: true, Description: "entry ID (from entries)"},
				{Name: "project_id", Type: "integer", Description: "new project ID"},
				pProjectRef,
				{Name: "task_id", Type: "integer", Description: "new task ID"},
				pTaskRef,
				{Name: "date", Type: "string", Description: "new date, YYYY-MM-DD"},
				pHours,
				{Name: "description", Type: "string", Description: "new description"},
				pDry}}),
		write(mcp.Tool{Name: "entries_delete", Title: "Delete a timesheet entry", Command: []string{"entries", "delete"}, Destructive: true, Idempotent: true,
			Description: "Delete a timesheet entry and return it as it was. Same JSON as `odoo-work-cli entries delete --json`.",
			Params: []mcp.Param{
				{Name: "id", Type: "integer", Required: true, Positional: true, Description: "entry ID (from entries)"}}}),
		write(mcp.Tool{Name: "clock_in", Title: "Clock in", Command: []string{"clock", "in"},
			Description: "Start attendance now (or at a past time) and return the running record. conflict when already clocked in. Same JSON as `odoo-work-cli clock in --json`.",
			Params:      []mcp.Param{pAt}}),
		write(mcp.Tool{Name: "clock_out", Title: "Clock out", Command: []string{"clock", "out"},
			Description: "End the running attendance now (or at a past time) and return the record. conflict when not clocked in. Same JSON as `odoo-work-cli clock out --json`.",
			Params:      []mcp.Param{pAt}}),
		write(mcp.Tool{Name: "clock_add", Title: "Add an attendance record", Command: []string{"clock", "add"},
			Description: "Create one attendance record with check-in and check-out, for several records a day (e.g. around a break). conflict, and nothing written, when it overlaps a record. Same JSON as `odoo-work-cli clock add --json`.",
			Params: []mcp.Param{
				{Name: "date", Type: "string", Description: "the day, YYYY-MM-DD (default today)"},
				{Name: "in", Type: "string", Required: true, Description: "check-in, HH:MM or YYYY-MM-DD HH:MM"},
				{Name: "out", Type: "string", Required: true, Description: "check-out, HH:MM or YYYY-MM-DD HH:MM (a later day for overnight)"}}}),
		write(mcp.Tool{Name: "clock_edit", Title: "Set a day's attendance", Command: []string{"clock", "edit"}, Destructive: true, Idempotent: true,
			Description: "Set check-in and/or check-out of the day's attendance record, or create it when the day has none; returns before and after. Overwrites an existing record unless create_only. Same JSON as `odoo-work-cli clock edit --json`.",
			Params: []mcp.Param{
				{Name: "date", Type: "string", Description: "the day, YYYY-MM-DD (default today)"},
				{Name: "in", Type: "string", Description: "new check-in, HH:MM or YYYY-MM-DD HH:MM"},
				{Name: "out", Type: "string", Description: "new check-out, HH:MM or YYYY-MM-DD HH:MM"},
				{Name: "id", Type: "integer", Description: "the record to edit when the day has several (from clock_list)"},
				{Name: "create_only", Type: "boolean", Description: "only create; conflict, and nothing changed, when the day already has a record"}}}),
	}
}

// batchLineSchema is the JSON Schema of one line of entries_add_batch
// (booking.Line). Project and task each come as an ID or a reference.
var batchLineSchema = map[string]any{
	"type":                 "object",
	"additionalProperties": false,
	"required":             []string{"hours", "description"},
	"properties": map[string]any{
		"date":        map[string]any{"type": "string", "description": "YYYY-MM-DD (default today)"},
		"project_id":  map[string]any{"type": "integer", "minimum": 0, "description": "project ID (from projects); or give project"},
		"project":     map[string]any{"type": "string", "description": "project by name, alias or ID instead of project_id"},
		"task_id":     map[string]any{"type": "integer", "minimum": 0, "description": "task ID of that project (from tasks); or give task"},
		"task":        map[string]any{"type": "string", "description": "task by name, alias or ID instead of task_id; a name is matched within the project"},
		"hours":       map[string]any{"type": []string{"string", "number"}, "description": "a number (2.5) or H:MM (\"2:30\")"},
		"description": map[string]any{"type": "string", "description": "what was done"},
	},
}

func withRequired(p mcp.Param) mcp.Param {
	p.Required = true
	return p
}

// readOnlyTools keeps the tools that change nothing.
func readOnlyTools(tools []mcp.Tool) []mcp.Tool {
	return slices.DeleteFunc(tools, func(t mcp.Tool) bool { return !t.ReadOnly })
}

// keepOpen shares one client between calls: the per-call Deps.Close must
// not close it. The server closes the real client when it ends.
type keepOpen struct{ odoo.Client }

// Close does nothing; see keepOpen.
func (keepOpen) Close() {}

// mcpSetup is the server's setup in two stages. Loading the config is the
// stage that resolves 1Password references: all of them in one op call
// (the tools of one server need both the API key and the web session),
// recording a locked 1Password instead of failing, so the secrets that did
// resolve can be used. Creating the client is the stage that logs in to
// Odoo. They are cached separately: secrets once op answered, the client
// once the login succeeded.
type mcpSetup struct {
	loadConfig func(cfgFile string) (*config.DiscoverResult, error)
	newClient  func(cfg *config.Config) (odoo.Client, error)
}

// mcpStages is the real setup.
var mcpStages = mcpSetup{loadConfig: inspectKinded, newClient: newClient}

// sharedState caches the resolved config and the client for the life of
// the MCP server.
type sharedState struct {
	mu     sync.Mutex
	stages mcpSetup
	res    *config.DiscoverResult
	client odoo.Client
}

// setup is the setupFunc of every tool call. Before the client stage each
// call checks the secrets its command needs, so a command never logs in
// without them (#124). A failed client stage keeps the config, so a
// network error never costs another op call.
func (st *sharedState) setup(cfgFile string, needs config.Needs) (*config.Config, odoo.Client, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if err := st.loadLocked(cfgFile, needs); err != nil {
		return nil, nil, err
	}
	if err := st.res.Secrets.Check(needs); err != nil {
		return nil, nil, err
	}
	if st.client == nil {
		cl, err := st.stages.newClient(st.res.Config)
		if err != nil {
			return nil, nil, err
		}
		st.client = cl
	}
	return st.res.Config, keepOpen{st.client}, nil
}

// loadLocked loads the config unless the cached one serves needs or is
// final. A cached load in which 1Password was locked (or failed) serves
// the calls whose secrets did resolve without asking 1Password again; a
// call that needs one of the locked secrets loads again, one op call, so
// unlocking 1Password helps without a restart. A failed load is not kept.
func (st *sharedState) loadLocked(cfgFile string, needs config.Needs) error {
	if st.res != nil && (st.res.Secrets.Check(needs) == nil || complete(st.res)) {
		return nil
	}
	res, err := st.stages.loadConfig(cfgFile)
	if err != nil {
		return err
	}
	st.res = res
	return nil
}

// complete reports whether 1Password answered in res (or was not needed):
// loading again cannot change it.
func complete(res *config.DiscoverResult) bool {
	op := res.Secrets.OP
	return op != config.OPLocked && op != config.OPError
}

// inspect is doctor's inspectFunc: the cached load if it is complete,
// else a new load, which is kept for the next calls. So doctor at the
// start of a session is the one 1Password prompt.
func (st *sharedState) inspect(cfgFile string) (*config.DiscoverResult, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.res != nil && complete(st.res) {
		return st.res, nil
	}
	res, err := st.stages.loadConfig(cfgFile)
	if err != nil {
		return nil, err
	}
	st.res = res
	return res, nil
}

// resolve loads the config now (eager secrets), ignoring a failure: the
// first call reports it and tries again.
func (st *sharedState) resolve(cfgFile string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	_ = st.loadLocked(cfgFile, config.NeedAPI|config.NeedWeb)
}

// reset drops config and client, so the next call resolves secrets and
// logs in again (after an auth error: rotated key or password).
func (st *sharedState) reset() {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.res = nil
	st.dropClientLocked()
}

func (st *sharedState) dropClientLocked() {
	if st.client != nil {
		st.client.Close()
		st.client = nil
	}
}

func (st *sharedState) close() {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.dropClientLocked()
}

// SecretsEnvVar selects when the MCP server resolves 1Password secrets.
const SecretsEnvVar = manual.MCPSecretsEnv

// parseSecretsMode parses --secrets: "lazy" (default, on the first tool
// call) or "eager" (at server start).
//
// :param mode: the flag or environment value
// :returns: true for eager
func parseSecretsMode(mode string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", "lazy":
		return false, nil
	case "eager":
		return true, nil
	}
	return false, apperr.New(apperr.KindValidation, "--secrets must be eager or lazy, not %q", mode)
}

// newMCPServer returns the MCP server and a function that releases the
// Odoo client. Every tool call runs the CLI in-process with a fresh command
// tree (no flag state survives a call) and the global flags the server was
// started with. Config and secrets load on the first call that needs them,
// or before the first request with eager; they are kept once loaded, and
// dropped only by an auth error.
//
// :param global: persistent flags of the server (--config, --backend)
// :param stages: config and client factories
// :param readOnly: serve only the tools that change nothing
// :param eager: resolve the secrets now instead of on the first call
// :returns: the server and its close function
func newMCPServer(global []string, stages mcpSetup, readOnly, eager bool) (*mcp.Server, func()) {
	st := &sharedState{stages: stages}
	if eager && !usesFakeBackend(global) {
		st.resolve(cfgFileOf(global))
	}
	tools := mcpTools()
	if readOnly {
		tools = readOnlyTools(tools)
	}
	runCLI := func(_ context.Context, argv []string) (string, bool) {
		var out bytes.Buffer
		// The server's standard input is the protocol: no call may read it.
		code, err := runHooks(append(slices.Clone(global), argv...), &out, io.Discard,
			hooks{setup: st.setup, inspect: st.inspect, stdin: strings.NewReader("")})
		if err != nil && apperr.KindOf(err) == apperr.KindAuth {
			st.reset()
		}
		return out.String(), code != 0
	}
	return &mcp.Server{Name: MCPServerName, Version: version.Version, Instructions: mcpInstructions,
		Tools: tools, Run: runCLI}, st.close
}

// usesFakeBackend reports whether the global flags or the environment
// select the fake backend, which never needs secrets. An invalid backend
// is not "fake": the first call reports it.
func usesFakeBackend(global []string) bool {
	flag := ""
	for _, g := range global {
		if v, ok := strings.CutPrefix(g, "--backend="); ok {
			flag = v
		}
	}
	b, err := resolveBackend(flag)
	return err == nil && b == backendFake
}

// cfgFileOf returns the value of --config in the global flags.
func cfgFileOf(global []string) string {
	for _, g := range global {
		if v, ok := strings.CutPrefix(g, "--config="); ok {
			return v
		}
	}
	return ""
}

// mcpServerEntry is the entry of the "mcpServers" object of an MCP client.
type mcpServerEntry struct {
	Type    string   `json:"type"`
	Command string   `json:"command"`
	Args    []string `json:"args"`
}

func mcpCMD(stages mcpSetup, cfgFile, backend *string) *cobra.Command {
	var readOnly bool
	var secrets string
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "Run the MCP server on stdin/stdout (started by the MCP client)",
		Long: `Run a Model Context Protocol (MCP) server on standard input and output.

The MCP client (Claude Code, an IDE, any agent host) starts it as a child
process and talks newline-delimited JSON-RPC 2.0 with it: initialize, ping,
tools/list and tools/call. There is no port and no daemon. Protocol revisions
2025-11-25, 2025-06-18, 2025-03-26 and 2024-11-05 are supported.

Every tool is one command of this CLI. A call runs that command in-process
with --json, so validation, output fields and error kinds are exactly those of
the CLI. Read tools: whoami, doctor, projects, tasks, entries, timesheets,
clock_status, clock_list, day. Write tools: entries_add, entries_add_batch,
entries_import, entries_update, entries_delete, clock_in, clock_out,
clock_add, clock_edit. The tools carry the MCP annotations readOnlyHint,
destructiveHint and idempotentHint; entries_add_batch, entries_import,
entries_update, entries_delete and clock_edit are destructive.

A failed call is not a protocol error: it is a tool result with isError set
and the JSON error envelope {"error":{"kind":"…","message":"…"}}. Results
larger than 32 KiB come in pages; the second content item carries the cursor
of the next page.

Configuration and secrets load on the first tool call that needs them, not at
start: the server starts and lists its tools even with 1Password locked. All
secrets are resolved in one 1Password call; each tool call then checks the
secrets its command needs before it connects. A call whose secrets are
missing because 1Password is locked reports secrets_locked and the next such
call asks 1Password again; calls whose secrets did resolve (for example the
API key from the environment) work meanwhile. Once 1Password has answered,
the resolved secrets are kept for the life of the server, even when the Odoo
login fails (network), so 1Password is asked at most once; an auth error
discards them and the next call resolves again. The doctor tool shows the
state of every secret, and calling it first is the one 1Password prompt. With
--secrets eager (or ODOO_WORK_CLI_MCP_SECRETS=eager) the secrets resolve at
server start, so the 1Password prompt comes when the client starts; if that
fails the server still starts and calls report secrets_locked. The connection
is kept for the life of the server. The global flags --config and
--backend given before mcp apply to every call.

Nothing is written to standard output except protocol messages; standard
error stays empty.`,
		Example: `  # Register the server for Claude Code (user scope)
  claude mcp add --scope user odoo-work-cli -- odoo-work-cli mcp

  # Only the read tools, against the offline fake backend
  odoo-work-cli --backend fake mcp --read-only

  # Ask 1Password at client start instead of in the middle of a task
  claude mcp add --scope user odoo-work-cli -- odoo-work-cli mcp --secrets eager

  # One request by hand
  echo '{"jsonrpc":"2.0","id":1,"method":"tools/list"}' | odoo-work-cli mcp`,
		Annotations: map[string]string{
			manual.Group:          manual.GroupAgents,
			manual.Secrets:        "api, web",
			manual.StaticExamples: "true",
			manual.Env:            strings.Join(append(manual.OdooEnv(), manual.MCPSecretsEnv), ", "),
			manual.Output: "Only MCP protocol messages, one JSON-RPC 2.0 response per line on standard output. " +
				"A tool result's first content item is the --json output of the command; see the MCP tool reference.",
			manual.SeeAlso: "odoo-work-cli mcp print, odoo-work-cli llm, how-to/85-mcp.md, how-to/87-1password-prompts.md, reference/60-mcp-tools.md",
		},
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			var global []string
			if *cfgFile != "" {
				global = append(global, "--config="+*cfgFile)
			}
			if *backend != "" {
				global = append(global, "--backend="+*backend)
			}
			eager, err := parseSecretsMode(secrets)
			if err != nil {
				return err
			}
			s, closeFn := newMCPServer(global, stages, readOnly, eager)
			defer closeFn()
			return s.Serve(cmd.Context(), cmd.InOrStdin(), cmd.OutOrStdout())
		},
	}
	cmd.Flags().BoolVar(&readOnly, "read-only", false, "serve only the read tools (no entries_add, entries_add_batch, entries_import, entries_update, entries_delete, clock_in, clock_out, clock_add, clock_edit)")
	cmd.Flags().StringVar(&secrets, "secrets", os.Getenv(SecretsEnvVar), "when to resolve 1Password secrets: lazy (first tool call, default) or eager (at server start); env "+SecretsEnvVar)
	manual.SetFlagEnv(cmd.Flags(), "secrets", SecretsEnvVar)
	cmd.AddCommand(mcpPrintCMD())
	return cmd
}

func mcpPrintCMD() *cobra.Command {
	var binary string
	var asCommand, readOnly bool
	cmd := &cobra.Command{
		Use:   "print",
		Short: "Print the MCP client configuration for this server",
		Long: `Print the configuration an MCP client needs to start this server. Nothing is
written; copy the output where your client expects it.

By default the output is the JSON "mcpServers" block, as it goes into a
project's .mcp.json (Claude Code) or the MCP settings of another client:

  {"mcpServers": {"odoo-work-cli": {"type": "stdio", "command": "odoo-work-cli", "args": ["mcp"]}}}

With --command the output is the "claude mcp add" command line that
registers the server for the current user in Claude Code.

Use --binary for an absolute path when the client does not search PATH, and
--read-only to register a server without the write tools.`,
		Example: `  # JSON block for .mcp.json
  odoo-work-cli mcp print

  # Register with Claude Code, read tools only
  $(odoo-work-cli mcp print --command --read-only)

  # Absolute path for clients without PATH lookup
  odoo-work-cli mcp print --binary "$(command -v odoo-work-cli)"`,
		Annotations: map[string]string{
			manual.Offline:        "true",
			manual.StaticExamples: "true",
			manual.Output:         "The mcpServers JSON block, or with --command one claude mcp add command line.",
			manual.SeeAlso:        "odoo-work-cli mcp, how-to/85-mcp.md",
		},
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			args := []string{"mcp"}
			if readOnly {
				args = append(args, "--read-only")
			}
			w := cmd.OutOrStdout()
			if asCommand {
				_, err := fmt.Fprintln(w, "claude mcp add --scope user "+MCPServerName+" -- "+binary+" "+strings.Join(args, " "))
				return err
			}
			cfg := map[string]any{"mcpServers": map[string]any{
				MCPServerName: mcpServerEntry{Type: "stdio", Command: binary, Args: args},
			}}
			enc := json.NewEncoder(w)
			enc.SetIndent("", "  ")
			if err := enc.Encode(cfg); err != nil {
				return apperr.Wrap(apperr.KindInternal, err)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&binary, "binary", MCPServerName, "command used in the entry, e.g. an absolute path")
	cmd.Flags().BoolVar(&asCommand, "command", false, "print the claude mcp add command line instead of JSON")
	cmd.Flags().BoolVar(&readOnly, "read-only", false, "register the server with --read-only")
	return cmd
}
