package config

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/unkeyed/byname/internal/core"
	"github.com/unkeyed/byname/internal/panel"
)

// Settings is what PUT /v1/settings replaces. Every field is required
// except the monthly cap and raw retention, where null means none.
type Settings struct {
	Brand          SelfBrand       `json:"brand"`
	MatchMode      panel.MatchMode `json:"match_mode"`
	Market         string          `json:"market" jsonschema:"ISO 3166-1 alpha-2 country, such as US"`
	Language       string          `json:"language" jsonschema:"ISO 639-1 language, such as en"`
	TimeZone       string          `json:"time_zone" jsonschema:"IANA time zone, such as Europe/Berlin"`
	CheckEveryDays int             `json:"check_every_days" jsonschema:"1 to 30"`
	CheckTime      string          `json:"check_time" jsonschema:"HH:MM in time_zone"`
	SpendCapRunUSD float64         `json:"spend_cap_run_usd" jsonschema:"stop queueing calls once a check has spent this much"`
	// SpendCapMonthUSD stops a check from starting, and from queueing more
	// calls, once the calendar month's checks have spent this much.
	SpendCapMonthUSD *float64 `json:"spend_cap_month_usd"`
	Concurrency      int      `json:"concurrency" jsonschema:"1 to 32"`
	Retries          int      `json:"retries" jsonschema:"0 to 3"`
	TimeoutS         int      `json:"timeout_s" jsonschema:"30 to 600 seconds per call"`
	// Samples is read as 1 when a client that predates it leaves it out.
	Samples          int  `json:"samples" jsonschema:"1 to 5: times a check asks each question on each AI app and model; each time is another paid answer"`
	RawRetentionDays *int `json:"raw_retention_days" jsonschema:"days to keep raw responses, null keeps them forever"`
}

// SelfBrand is the instance's own brand. Domains are hostnames, the first
// the primary domain; a link to any of them or a subdomain is a citation.
type SelfBrand struct {
	Name    string   `json:"name"`
	Aliases []string `json:"aliases"`
	Domains []string `json:"domains"`
}

// SettingsView is the settings with the schedule's state.
type SettingsView struct {
	Settings
	ChecksPaused bool `json:"checks_paused"`
	// NextCheckAt stays null until onboarding is finished, so nothing runs
	// on schedule before setup is done.
	NextCheckAt *time.Time `json:"next_check_at"`
	// LastCheckAt is when the schedule last fired; LastCheck is the latest
	// check whatever started it.
	LastCheckAt *time.Time     `json:"last_check_at"`
	LastCheck   *LastCheck     `json:"last_check" jsonschema:"the latest check, whether the schedule, Run now or Start first check started it; null before the first"`
	NextCheck   *UpcomingCheck `json:"next_check" jsonschema:"the next scheduled check in the instance's time zone; null while paused or before onboarding is finished"`
	UpdatedAt   time.Time      `json:"updated_at"`
	OnboardedAt *time.Time     `json:"onboarded_at" jsonschema:"when onboarding was finished, null before"`
	// BrandedTerms decide brand against non-brand search queries; set with
	// PUT /v1/settings/branded-terms.
	BrandedTerms        []string `json:"branded_terms" jsonschema:"lowercased; a Search Console query containing one is brand"`
	BrandedTermsDefault bool     `json:"branded_terms_default" jsonschema:"true while the terms are the brand's name and aliases"`
}

const settingsColumns = `match_mode, market, language, time_zone, check_every_days,
	to_char(check_time, 'HH24:MI'), spend_cap_run_usd::float8, spend_cap_month_usd::float8, concurrency, retries,
	timeout_s, samples, raw_retention_days, checks_paused, next_check_at, last_check_at, updated_at, onboarded_at`

func (s *Service) Settings(ctx context.Context) (SettingsView, error) {
	return s.settingsView(ctx, s.db)
}

// LastCheck is the latest check, whatever started it.
type LastCheck struct {
	RunID      int64      `json:"run_id"`
	Trigger    string     `json:"trigger" jsonschema:"scheduled, or run_now for Run now and Start first check"`
	Status     string     `json:"status" jsonschema:"queued, running, completed, capped, refused or failed"`
	QueuedAt   time.Time  `json:"queued_at"`
	StartedAt  *time.Time `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at"`
}

// UpcomingCheck is the next scheduled check in the instance's own time
// zone, so the app can say "tomorrow at 06:00, then every 3 days".
type UpcomingCheck struct {
	At            time.Time `json:"at"`
	LocalDate     string    `json:"local_date" jsonschema:"YYYY-MM-DD in time_zone"`
	LocalTime     string    `json:"local_time" jsonschema:"HH:MM in time_zone"`
	DaysAway      int       `json:"days_away" jsonschema:"calendar days from today in time_zone: 0 is today, 1 tomorrow"`
	ThenEveryDays int       `json:"then_every_days"`
}

func (s *Service) settingsView(ctx context.Context, q querier) (SettingsView, error) {
	var b pgx.Batch
	v := s.queueSettings(&b)
	err := q.SendBatch(ctx, &b).Close()
	return *v, err
}

// queueSettings adds the settings' reads to b. The view is complete once b
// has run.
func (s *Service) queueSettings(b *pgx.Batch) *SettingsView {
	v := &SettingsView{}
	b.Queue(`SELECT ` + settingsColumns + ` FROM instance_settings`).QueryRow(func(row pgx.Row) error {
		err := row.Scan(
			&v.MatchMode, &v.Market, &v.Language, &v.TimeZone, &v.CheckEveryDays, &v.CheckTime,
			&v.SpendCapRunUSD, &v.SpendCapMonthUSD, &v.Concurrency, &v.Retries, &v.TimeoutS,
			&v.Samples, &v.RawRetentionDays, &v.ChecksPaused, &v.NextCheckAt, &v.LastCheckAt, &v.UpdatedAt, &v.OnboardedAt)
		if err == nil && v.NextCheckAt != nil && !v.ChecksPaused {
			v.NextCheck = upcoming(*v.NextCheckAt, s.now(), v.Schedule())
		}
		return err
	})
	v.Brand = SelfBrand{Aliases: []string{}, Domains: []string{}}
	b.Queue(`SELECT name, aliases, domains FROM brand WHERE kind = 'self'`).QueryRow(func(row pgx.Row) error {
		return optional(row.Scan(&v.Brand.Name, &v.Brand.Aliases, &v.Brand.Domains))
	})
	b.Queue(`SELECT id, trigger, status, queued_at, started_at, finished_at FROM run ORDER BY id DESC LIMIT 1`).QueryRow(func(row pgx.Row) error {
		var last LastCheck
		err := row.Scan(&last.RunID, &last.Trigger, &last.Status, &last.QueuedAt, &last.StartedAt, &last.FinishedAt)
		if err == nil {
			v.LastCheck = &last
		}
		return optional(err)
	})
	b.Queue(selectBrandedTerms).QueryRow(func(row pgx.Row) (err error) {
		v.BrandedTerms, v.BrandedTermsDefault, err = scanBrandedTerms(row)
		return err
	})
	return v
}

// optional is err unless it only says that there was no row.
func optional(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	return err
}

func upcoming(at, now time.Time, sch Schedule) *UpcomingCheck {
	local, today := at.In(sch.Location), now.In(sch.Location)
	day := func(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC) }
	return &UpcomingCheck{At: at, LocalDate: local.Format(time.DateOnly), LocalTime: local.Format("15:04"),
		DaysAway: int(day(local).Sub(day(today)).Hours() / 24), ThenEveryDays: sch.Days}
}

var (
	countryCode  = regexp.MustCompile(`^[A-Z]{2}$`)
	languageCode = regexp.MustCompile(`^[a-z]{2}$`)
)

func (in *Settings) validate() error {
	in.Brand.Name = oneLine(in.Brand.Name)
	in.Brand.Aliases = words(in.Brand.Aliases)
	var err error
	if in.Brand.Domains, err = hostnames("brand.domains", in.Brand.Domains); err != nil {
		return err
	}
	if in.MatchMode == "" {
		in.MatchMode = panel.MatchWholeWord
	}
	if in.Samples == 0 {
		in.Samples = 1
	}
	_, clockErr := time.Parse("15:04", in.CheckTime)
	_, zoneErr := time.LoadLocation(in.TimeZone)
	for _, c := range []struct {
		bad bool
		msg string
	}{
		{len([]rune(in.Brand.Name)) < 2 || len([]rune(in.Brand.Name)) > 80, "brand.name must be 2 to 80 characters"},
		{len(in.Brand.Domains) == 0, "brand.domains needs your primary domain, such as example.com"},
		{in.MatchMode != panel.MatchWholeWord && in.MatchMode != panel.MatchSelfAnywhere, "match_mode must be whole_word or self_anywhere"},
		{!countryCode.MatchString(in.Market), "market must be an ISO 3166-1 alpha-2 country code such as US"},
		{!languageCode.MatchString(in.Language), "language must be an ISO 639-1 code such as en"},
		{in.TimeZone == "" || zoneErr != nil, "time_zone must be an IANA name such as Europe/Berlin"},
		{in.CheckEveryDays < 1 || in.CheckEveryDays > 30, "check_every_days must be 1 to 30"},
		{clockErr != nil, "check_time must be HH:MM, such as 06:00"},
		{!(in.SpendCapRunUSD > 0), "spend_cap_run_usd must be more than 0"},
		{in.SpendCapMonthUSD != nil && !(*in.SpendCapMonthUSD > 0), "spend_cap_month_usd must be more than 0, or null for none"},
		{in.Concurrency < 1 || in.Concurrency > 32, "concurrency must be 1 to 32"},
		{in.Retries < 0 || in.Retries > 3, "retries must be 0 to 3"},
		{in.TimeoutS < 30 || in.TimeoutS > 600, "timeout_s must be 30 to 600"},
		{in.Samples < 1 || in.Samples > 5, "samples must be 1 to 5"},
		{in.RawRetentionDays != nil && *in.RawRetentionDays < 1, "raw_retention_days must be at least 1, or null to keep raw responses forever"},
	} {
		if c.bad {
			return fmt.Errorf("%w: %s", core.ErrInvalid, c.msg)
		}
	}
	return nil
}

// PutSettings replaces the settings and the instance's own brand. Once
// onboarding is finished, a schedule change recomputes the next check.
func (s *Service) PutSettings(ctx context.Context, in Settings) (SettingsView, error) {
	if err := in.validate(); err != nil {
		return SettingsView{}, err
	}
	var out SettingsView
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		old, err := s.settingsView(ctx, tx)
		if err != nil {
			return err
		}
		if err := freeName(ctx, tx, in.Brand.Name); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO brand (name, aliases, domains, kind) VALUES ($1, $2, $3, 'self')
			ON CONFLICT (kind) WHERE kind = 'self'
			DO UPDATE SET name = excluded.name, aliases = excluded.aliases, domains = excluded.domains, updated_at = now()`,
			in.Brand.Name, in.Brand.Aliases, in.Brand.Domains)
		if isUniqueViolation(err, "brand_name") {
			return fmt.Errorf("%w: a competitor or technology is already named %q; rename or delete it first", core.ErrConflict, in.Brand.Name)
		}
		if err != nil {
			return err
		}
		next := old.NextCheckAt
		changed := old.CheckEveryDays != in.CheckEveryDays || old.CheckTime != in.CheckTime || old.TimeZone != in.TimeZone
		if old.OnboardedAt != nil && (next == nil || changed) {
			n := NextCheck(s.now(), old.LastCheckAt, in.Schedule())
			next = &n
		}
		_, err = tx.Exec(ctx, `UPDATE instance_settings SET match_mode = $1, market = $2, language = $3, time_zone = $4,
			check_every_days = $5, check_time = $6::time, spend_cap_run_usd = $7, spend_cap_month_usd = $8,
			concurrency = $9, retries = $10, timeout_s = $11, raw_retention_days = $12, next_check_at = $13, samples = $14, updated_at = now()`,
			in.MatchMode, in.Market, in.Language, in.TimeZone, in.CheckEveryDays, in.CheckTime, in.SpendCapRunUSD,
			in.SpendCapMonthUSD, in.Concurrency, in.Retries, in.TimeoutS, in.RawRetentionDays, next, in.Samples)
		if err != nil {
			return err
		}
		rules := old.MatchMode != in.MatchMode || old.Brand.Name != in.Brand.Name ||
			!slices.Equal(old.Brand.Aliases, in.Brand.Aliases) || !slices.Equal(old.Brand.Domains, in.Brand.Domains)
		if rules {
			err = rederive(ctx, tx)
		} else {
			err = markBrandQuestions(ctx, tx)
		}
		if err != nil {
			return err
		}
		out, err = s.settingsView(ctx, tx)
		return err
	})
	if err == nil {
		s.rescored()
	}
	return out, err
}

// SetPaused pauses or resumes scheduled checks. Resuming moves a next
// check that passed while paused to the next one due, so resuming never
// starts a check by itself. Run now works either way.
func (s *Service) SetPaused(ctx context.Context, paused bool) (SettingsView, error) {
	var out SettingsView
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		cur, err := s.settingsView(ctx, tx)
		if err != nil {
			return err
		}
		next := cur.NextCheckAt
		if !paused && next != nil && !next.After(s.now()) {
			n := NextCheck(s.now(), cur.LastCheckAt, cur.Schedule())
			next = &n
		}
		if _, err := tx.Exec(ctx, `UPDATE instance_settings SET checks_paused = $1, next_check_at = $2, updated_at = now()`, paused, next); err != nil {
			return err
		}
		out, err = s.settingsView(ctx, tx)
		return err
	})
	return out, err
}

// Schedule is when checks run: every Days days at Clock in Location.
type Schedule struct {
	Days     int
	Hour     int
	Minute   int
	Location *time.Location
}

// Schedule parses the validated schedule fields.
func (in Settings) Schedule() Schedule {
	loc, err := time.LoadLocation(in.TimeZone)
	if err != nil {
		loc = time.UTC
	}
	t, _ := time.Parse("15:04", in.CheckTime)
	return Schedule{Days: in.CheckEveryDays, Hour: t.Hour(), Minute: t.Minute(), Location: loc}
}

// NextCheck is when the next check is due: Days after the last one's day,
// at the scheduled time. With no last check, or when that time has already
// passed, it is the next scheduled time from now, so a schedule change
// never makes a check due at once.
func NextCheck(now time.Time, last *time.Time, s Schedule) time.Time {
	local := now.In(s.Location)
	first := time.Date(local.Year(), local.Month(), local.Day(), s.Hour, s.Minute, 0, 0, s.Location)
	if first.Before(now) {
		first = time.Date(local.Year(), local.Month(), local.Day()+1, s.Hour, s.Minute, 0, 0, s.Location)
	}
	if last == nil {
		return first
	}
	l := last.In(s.Location)
	due := time.Date(l.Year(), l.Month(), l.Day()+s.Days, s.Hour, s.Minute, 0, 0, s.Location)
	if due.Before(now) {
		return first
	}
	return due
}
