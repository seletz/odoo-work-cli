package odoo

import (
	"errors"
	"fmt"
	"sort"

	"github.com/seletz/odoo-work-cli/internal/apperr"
	"github.com/seletz/odoo-work-cli/internal/config"
	goOdoo "github.com/skilld-labs/go-odoo"
)

// XMLRPCClient implements Client using the Odoo XML-RPC API.
// For operations that require an authenticated web session (e.g. attendance
// toggle), it lazily initializes a JSON-RPC session using WebPassword.
type XMLRPCClient struct {
	client      *goOdoo.Client
	login       string
	models      map[string]config.ModelConfig
	url         string
	database    string
	webPassword string
	totpSecret  string
	jsonRPC     *jsonRPCSession
	// webPasswordUnresolved: an op:// reference for the web password is
	// configured but was not resolved.
	webPasswordUnresolved bool
	// attendance pins the attendance employee ([attendance], #134);
	// pinned caches its resolution.
	attendance config.AttendanceConfig
	pinned     *UserEmployee
}

// MarkWebPasswordUnresolved records that the web password is configured as
// an op:// reference which could not be resolved, so that a missing web
// password is reported as secrets_locked instead of config.
func (x *XMLRPCClient) MarkWebPasswordUnresolved() { x.webPasswordUnresolved = true }

// requireWebPassword returns a typed error when the web session cannot be
// used for lack of the login password. Callers check it before they read
// or change anything.
//
// :returns: nil, or a secrets_locked or config error
func (x *XMLRPCClient) requireWebPassword() error {
	switch {
	case x.webPassword != "":
		return nil
	case x.webPasswordUnresolved:
		return apperr.New(apperr.KindSecretsLocked, "web password required for clock in/out: its op:// reference in [op_secrets] could not be resolved (is the 1Password CLI op on PATH and unlocked?)")
	default:
		return apperr.New(apperr.KindConfig, "web password not configured; required for clock in/out (set password in [op_secrets] or the ODOO_WEB_PASSWORD env var)")
	}
}

// NewXMLRPCClient creates a new Odoo client and authenticates via XML-RPC.
// The webPassword is the user's Odoo login password (not the API key) and
// is used for JSON-RPC session auth when calling web controllers.
// Pass empty string if not available (clock in/out will be unavailable).
func NewXMLRPCClient(url, database, username, password, webPassword, totpSecret string, models map[string]config.ModelConfig) (*XMLRPCClient, error) {
	c, err := goOdoo.NewClient(&goOdoo.ClientConfig{
		Admin:    username,
		Password: password,
		Database: database,
		URL:      url,
	})
	if err != nil {
		return nil, fmt.Errorf("connecting to odoo: %w", err)
	}
	return &XMLRPCClient{
		client:      c,
		login:       username,
		models:      models,
		url:         url,
		database:    database,
		webPassword: webPassword,
		totpSecret:  totpSecret,
	}, nil
}

// Close closes the underlying XML-RPC connections.
func (x *XMLRPCClient) Close() {
	x.client.Close()
}

// jsonSession returns a lazily-initialized JSON-RPC session.
// Uses WebPassword (the actual Odoo login password) for session auth,
// since API keys are rejected by Odoo's web session authenticate
// (it passes interactive: true which skips API key checking).
func (x *XMLRPCClient) jsonSession() (*jsonRPCSession, error) {
	if err := x.requireWebPassword(); err != nil {
		return nil, err
	}
	if x.jsonRPC == nil {
		x.jsonRPC = newJSONRPCSession(x.url, x.database, x.login, x.webPassword, x.totpSecret)
	}
	return x.jsonRPC, nil
}

// searchReadRaw calls ExecuteKw("search_read", ...) and returns raw maps.
func (x *XMLRPCClient) searchReadRaw(model string, criteria *goOdoo.Criteria, opts *goOdoo.Options) ([]map[string]interface{}, error) {
	resp, err := x.client.ExecuteKw("search_read", model, []interface{}{*criteria}, opts)
	if err != nil {
		return nil, err
	}
	if resp == nil {
		return nil, nil
	}
	items, ok := resp.([]interface{})
	if !ok {
		return nil, fmt.Errorf("unexpected response type %T", resp)
	}
	result := make([]map[string]interface{}, 0, len(items))
	for _, item := range items {
		m, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		result = append(result, m)
	}
	return result, nil
}

// extractMany2OneName extracts the display name from a Many2One field value.
// Many2One fields are represented as [id, name] or false in XML-RPC.
func extractMany2OneName(v interface{}) string {
	if v == nil || v == false {
		return ""
	}
	arr, ok := v.([]interface{})
	if !ok || len(arr) < 2 {
		return ""
	}
	name, _ := arr[1].(string)
	return name
}

// extractMany2OneID extracts the numeric ID from a Many2One field value.
// Many2One fields are represented as [id, name] or false in XML-RPC.
func extractMany2OneID(v interface{}) int64 {
	if v == nil || v == false {
		return 0
	}
	arr, ok := v.([]interface{})
	if !ok || len(arr) < 1 {
		return 0
	}
	switch id := arr[0].(type) {
	case int64:
		return id
	case float64:
		return int64(id)
	default:
		return 0
	}
}

// extractFieldValue extracts a field value as a string based on its Odoo type.
func extractFieldValue(v interface{}, fieldType string) string {
	if v == nil || v == false {
		return ""
	}
	switch fieldType {
	case "many2one":
		return extractMany2OneName(v)
	case "char", "selection", "text":
		s, _ := v.(string)
		return s
	case "boolean":
		b, _ := v.(bool)
		if b {
			return "true"
		}
		return "false"
	case "integer":
		switch n := v.(type) {
		case int64:
			return fmt.Sprintf("%d", n)
		case float64:
			return fmt.Sprintf("%d", int64(n))
		}
		return fmt.Sprintf("%v", v)
	case "float":
		switch n := v.(type) {
		case float64:
			return fmt.Sprintf("%.2f", n)
		case int64:
			return fmt.Sprintf("%.2f", float64(n))
		}
		return fmt.Sprintf("%v", v)
	default:
		return fmt.Sprintf("%v", v)
	}
}

// extractExtraFields reads configured extra fields from a raw record map.
func (x *XMLRPCClient) extractExtraFields(modelKey string, record map[string]interface{}) map[string]string {
	mc, ok := x.models[modelKey]
	if !ok || len(mc.ExtraFields) == 0 {
		return nil
	}
	extras := make(map[string]string, len(mc.ExtraFields))
	for _, ef := range mc.ExtraFields {
		v := record[ef.Field]
		extras[ef.Name] = extractFieldValue(v, ef.Type)
	}
	return extras
}

// filtersForModel returns configured default filters for the given model key.
func (x *XMLRPCClient) filtersForModel(modelKey string) []config.Filter {
	if x.models == nil {
		return nil
	}
	mc, ok := x.models[modelKey]
	if !ok || len(mc.Filters) == 0 {
		return nil
	}
	return mc.Filters
}

// applyCriteriaFilters adds configured default filters for the given model
// to the criteria.
func (x *XMLRPCClient) applyCriteriaFilters(criteria *goOdoo.Criteria, modelKey string) {
	for _, f := range x.filtersForModel(modelKey) {
		criteria.Add(f.Field, f.Op, f.Value)
	}
}

// ListProjects returns projects from Odoo with configured filters applied.
func (x *XMLRPCClient) ListProjects() ([]ProjectInfo, error) {
	return x.listProjects(true, "")
}

// SearchProjects returns projects whose name or customer contains text
// (case-insensitive, evaluated by Odoo), with configured filters applied.
func (x *XMLRPCClient) SearchProjects(text string) ([]ProjectInfo, error) {
	return x.listProjects(true, text)
}

// ListAllProjects returns all projects from Odoo, ignoring configured filters.
func (x *XMLRPCClient) ListAllProjects() ([]ProjectInfo, error) {
	return x.listProjects(false, "")
}

// projectCriteria builds the project search domain. Configured filters are
// only added when filtered is true. A non-empty search adds a
// case-insensitive match on the name OR the customer, ANDed with the rest.
func (x *XMLRPCClient) projectCriteria(filtered bool, search string) *goOdoo.Criteria {
	criteria := goOdoo.NewCriteria()
	if filtered {
		x.applyCriteriaFilters(criteria, "project")
	}
	if search != "" {
		criteria.Or(
			goOdoo.NewCriterion("name", "ilike", search),
			goOdoo.NewCriterion("partner_id", "ilike", search),
		)
	}
	return criteria
}

// taskCriteria builds the task search domain. Configured filters are only
// added when filtered is true; projectID <= 0 means all projects; a
// non-empty search adds a case-insensitive name match.
func (x *XMLRPCClient) taskCriteria(projectID int64, filtered bool, search string) *goOdoo.Criteria {
	criteria := goOdoo.NewCriteria()
	if filtered {
		x.applyCriteriaFilters(criteria, "task")
	}
	if projectID > 0 {
		criteria.Add("project_id", "=", projectID)
	}
	if search != "" {
		criteria.Add("name", "ilike", search)
	}
	return criteria
}

// listProjects is the shared implementation for the project list methods.
func (x *XMLRPCClient) listProjects(filtered bool, search string) ([]ProjectInfo, error) {
	criteria := x.projectCriteria(filtered, search)

	// Build field list: standard fields + configured extra fields.
	fields := []string{"id", "name", "active", "partner_id", "company_id", "stage_id", "user_id"}
	if mc, ok := x.models["project"]; ok {
		for _, ef := range mc.ExtraFields {
			fields = append(fields, ef.Field)
		}
	}
	opts := goOdoo.NewOptions().FetchFields(fields...)

	records, err := x.searchReadRaw("project.project", criteria, opts)
	if err != nil {
		if IsNotFound(err) {
			return []ProjectInfo{}, nil
		}
		return nil, fmt.Errorf("fetching projects: %w", err)
	}

	result := make([]ProjectInfo, 0, len(records))
	for _, r := range records {
		info := ProjectInfo{
			Customer:       extractMany2OneName(r["partner_id"]),
			Company:        extractMany2OneName(r["company_id"]),
			CompanyID:      extractMany2OneID(r["company_id"]),
			Stage:          extractMany2OneName(r["stage_id"]),
			ProjectManager: extractMany2OneName(r["user_id"]),
			ExtraFields:    x.extractExtraFields("project", r),
		}
		if id, ok := r["id"].(int64); ok {
			info.ID = id
		} else if id, ok := r["id"].(float64); ok {
			info.ID = int64(id)
		}
		if name, ok := r["name"].(string); ok {
			info.Name = name
		}
		if active, ok := r["active"].(bool); ok {
			info.Active = active
		}
		result = append(result, info)
	}
	return result, nil
}

// ListTasks returns tasks from Odoo with configured filters applied.
// Pass projectID <= 0 to list all tasks.
func (x *XMLRPCClient) ListTasks(projectID int64) ([]TaskInfo, error) {
	return x.listTasks(projectID, true, "")
}

// SearchTasks returns tasks whose name contains text (case-insensitive,
// evaluated by Odoo), with configured filters applied. Pass projectID <= 0
// to search all projects.
func (x *XMLRPCClient) SearchTasks(projectID int64, text string) ([]TaskInfo, error) {
	return x.listTasks(projectID, true, text)
}

// ListAllTasks returns tasks from Odoo, ignoring configured filters.
// Pass projectID <= 0 to list all tasks.
func (x *XMLRPCClient) ListAllTasks(projectID int64) ([]TaskInfo, error) {
	return x.listTasks(projectID, false, "")
}

// listTasks is the shared implementation for the task list methods.
func (x *XMLRPCClient) listTasks(projectID int64, filtered bool, search string) ([]TaskInfo, error) {
	criteria := x.taskCriteria(projectID, filtered, search)

	fields := []string{"id", "name", "active", "project_id", "stage_id", "company_id"}
	opts := goOdoo.NewOptions().FetchFields(fields...)

	records, err := x.searchReadRaw("project.task", criteria, opts)
	if IsNotFound(err) {
		return []TaskInfo{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("fetching tasks: %w", err)
	}

	result := make([]TaskInfo, 0, len(records))
	for _, r := range records {
		info := TaskInfo{
			Project:   extractMany2OneName(r["project_id"]),
			ProjectID: extractMany2OneID(r["project_id"]),
			Company:   extractMany2OneName(r["company_id"]),
			CompanyID: extractMany2OneID(r["company_id"]),
			Stage:     extractMany2OneName(r["stage_id"]),
		}
		if id, ok := r["id"].(int64); ok {
			info.ID = id
		} else if id, ok := r["id"].(float64); ok {
			info.ID = int64(id)
		}
		if name, ok := r["name"].(string); ok {
			info.Name = name
		}
		if active, ok := r["active"].(bool); ok {
			info.Active = active
		}
		result = append(result, info)
	}
	return result, nil
}

// timesheetCriteria builds the search domain for the user's timesheet
// entries in the given date range. Configured [models.timesheet] filters
// are only added when applyFilters is true.
func (x *XMLRPCClient) timesheetCriteria(dateFrom, dateTo string, applyFilters bool) *goOdoo.Criteria {
	criteria := goOdoo.NewCriteria().
		Add("date", ">=", dateFrom).
		Add("date", "<=", dateTo).
		Add("user_id.login", "=", x.login)
	if applyFilters {
		x.applyCriteriaFilters(criteria, "timesheet")
	}
	return criteria
}

// ListTimesheets returns timesheet entries for the given date range,
// applying configured filters.
func (x *XMLRPCClient) ListTimesheets(dateFrom, dateTo string) ([]TimesheetEntry, error) {
	return x.listTimesheets(dateFrom, dateTo, true)
}

// ListAllTimesheets returns timesheet entries for the given date range,
// ignoring configured filters. Entries booked on another company's project
// carry that company's company_id, so a configured company filter would
// silently hide the user's own bookings (issue #58).
func (x *XMLRPCClient) ListAllTimesheets(dateFrom, dateTo string) ([]TimesheetEntry, error) {
	return x.listTimesheets(dateFrom, dateTo, false)
}

func (x *XMLRPCClient) listTimesheets(dateFrom, dateTo string, applyFilters bool) ([]TimesheetEntry, error) {
	criteria := x.timesheetCriteria(dateFrom, dateTo, applyFilters)

	opts := goOdoo.NewOptions().FetchFields(timesheetFields...)

	records, err := x.searchReadRaw("account.analytic.line", criteria, opts)
	if IsNotFound(err) {
		return []TimesheetEntry{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("fetching timesheets: %w", err)
	}

	result := make([]TimesheetEntry, 0, len(records))
	for _, r := range records {
		result = append(result, parseTimesheetRecord(r))
	}
	return result, nil
}

// timesheetFields are the account.analytic.line fields read for a TimesheetEntry.
var timesheetFields = []string{"id", "date", "project_id", "task_id", "name", "unit_amount", "employee_id", "validated_status", "company_id"}

// parseTimesheetRecord converts a raw account.analytic.line record.
func parseTimesheetRecord(r map[string]interface{}) TimesheetEntry {
	entry := TimesheetEntry{
		ProjectID: extractMany2OneID(r["project_id"]),
		Project:   extractMany2OneName(r["project_id"]),
		TaskID:    extractMany2OneID(r["task_id"]),
		Task:      extractMany2OneName(r["task_id"]),
		Employee:  extractMany2OneName(r["employee_id"]),
		Company:   extractMany2OneName(r["company_id"]),
	}
	if id, ok := r["id"].(int64); ok {
		entry.ID = id
	} else if id, ok := r["id"].(float64); ok {
		entry.ID = int64(id)
	}
	if name, ok := r["name"].(string); ok {
		entry.Name = name
	}
	if date, ok := r["date"].(string); ok {
		entry.Date = date
	}
	if hours, ok := r["unit_amount"].(float64); ok {
		entry.Hours = hours
	}
	if status, ok := r["validated_status"].(string); ok {
		entry.ValidatedStatus = status
	}
	return entry
}

// GetTimesheet returns a single timesheet entry by ID. Returns an
// apperr.KindNotFound error if the entry does not exist or is not visible.
func (x *XMLRPCClient) GetTimesheet(id int64) (*TimesheetEntry, error) {
	criteria := goOdoo.NewCriteria().Add("id", "=", id)
	opts := goOdoo.NewOptions().FetchFields(timesheetFields...)
	records, err := x.searchReadRaw("account.analytic.line", criteria, opts)
	if err != nil && !IsNotFound(err) {
		return nil, fmt.Errorf("fetching timesheet %d: %w", id, err)
	}
	if len(records) == 0 {
		return nil, apperr.New(apperr.KindNotFound, "timesheet entry %d not found", id)
	}
	entry := parseTimesheetRecord(records[0])
	return &entry, nil
}

// GetFields returns field metadata for the given Odoo model.
func (x *XMLRPCClient) GetFields(model string) ([]FieldInfo, error) {
	resp, err := x.client.FieldsGet(model, goOdoo.NewOptions())
	if err != nil {
		return nil, fmt.Errorf("fetching fields for %s: %w", model, err)
	}

	result := make([]FieldInfo, 0, len(resp))
	for name, raw := range resp {
		info := FieldInfo{Name: name}
		if attrs, ok := raw.(map[string]interface{}); ok {
			if t, ok := attrs["type"].(string); ok {
				info.Type = t
			}
			if s, ok := attrs["string"].(string); ok {
				info.String = s
			}
			if r, ok := attrs["required"].(bool); ok {
				info.Required = r
			}
		}
		result = append(result, info)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].Name < result[j].Name
	})
	return result, nil
}

// WhoAmI returns the identity of the currently authenticated user.
// Only the displayed fields are requested: an unrestricted res.users read
// touches fields backed by res.users.log, which non-admin users may not read.
func (x *XMLRPCClient) WhoAmI() (*UserInfo, error) {
	criteria := goOdoo.NewCriteria().Add("login", "=", x.login)
	opts := goOdoo.NewOptions().FetchFields("name", "login", "email", "company_id").Limit(1)
	records, err := x.searchReadRaw("res.users", criteria, opts)
	if err != nil {
		return nil, fmt.Errorf("fetching user: %w", err)
	}
	if len(records) == 0 {
		return nil, apperr.New(apperr.KindNotFound, "user %q not found", x.login)
	}

	r := records[0]
	info := &UserInfo{
		Company: extractMany2OneName(r["company_id"]),
	}
	if id, ok := r["id"].(int64); ok {
		info.ID = id
	} else if id, ok := r["id"].(float64); ok {
		info.ID = int64(id)
	}
	if name, ok := r["name"].(string); ok {
		info.Name = name
	}
	if login, ok := r["login"].(string); ok {
		info.Login = login
	}
	if email, ok := r["email"].(string); ok {
		info.Email = email
	}

	// The identity is useful without the employees (no hr app, access
	// rules), so a failure is reported, not returned.
	info.Employees, err = x.userEmployees()
	var pinErr pinError
	switch {
	case errors.As(err, &pinErr):
		info.PinError = pinErr.Error()
	case err != nil:
		info.EmployeeError = err.Error()
	}
	x.fillLastAttendance(info.Employees)

	return info, nil
}
