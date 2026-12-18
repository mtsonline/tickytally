package lists

import (
	"context"
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/auth"
	"github.com/mtsonline/tickytally/internal/db"
	"github.com/mtsonline/tickytally/internal/plugin"
)

// Question kinds of a questionnaire (complex survey). Choice kinds store
// their answers in item_marks, value kinds in item_responses; section and
// page only structure the questionnaire.
var questionKinds = map[string]bool{"choice": true, "choices": true, "yesno": true, "scale": true, "slider": true, "number": true,
	"date": true, "text": true, "textarea": true, "section": true, "page": true}

func choiceKind(k string) bool { return k == "" || k == "choice" || k == "choices" || k == "yesno" }

func valueKind(k string) bool {
	return k == "scale" || k == "slider" || k == "number" || k == "date" || k == "text" || k == "textarea"
}

// yesNoAnswers are the fixed answers of a yes/no question.
var yesNoAnswers = []DateAnswer{{ID: "yes", Counts: true}, {ID: "no"}}

// QuestionConfig holds the limits of scale, slider and number questions.
type QuestionConfig struct {
	Min  *float64 `json:"min,omitempty"`
	Max  *float64 `json:"max,omitempty"`
	Step *float64 `json:"step,omitempty"` // slider: distance between two values
	Low  string   `json:"low,omitempty"`  // scale, slider: label of the lowest value
	High string   `json:"high,omitempty"` // scale, slider: label of the highest value
}

// Response is a free answer (scale, number, date, text) of one person.
type Response struct {
	Who   Person `json:"who"`
	Value string `json:"value"`
}

const (
	maxShortText = 500
	maxTextarea  = 5000
	maxLabel     = 50
	maxNumber    = 1e9
	maxSlider    = 1e6   // slider: limits within ±maxSlider
	maxSteps     = 10000 // slider: at most this many steps
)

// cleanQuestion checks kind, required flag and limits of a question. Lists
// without own answers per point (all but the complex survey) have plain
// choice points.
func cleanQuestion(in *ItemInput, def plugin.ListTypeDef) error {
	if !def.ItemAnswers {
		in.Kind, in.Required, in.Config = "choice", false, nil
		return nil
	}
	if in.Kind == "" {
		in.Kind = "choice"
	}
	if !questionKinds[in.Kind] || (in.Kind == "page" && !def.Pages) { // pages only in a questionnaire
		return apperr.BadRequest("err.question_kind")
	}
	if in.Kind == "page" { // a page break: the next question brings title and text
		in.Title, in.Description = "", ""
	}
	if !choiceKind(in.Kind) || in.Kind == "yesno" {
		in.Answers = nil // no own answer options
	}
	if in.Kind == "section" || in.Kind == "page" {
		in.Required, in.Capacity = false, 0
	}
	if valueKind(in.Kind) {
		in.Capacity = 0
	}
	c := in.Config
	switch in.Kind {
	case "scale":
		if c == nil {
			c = &QuestionConfig{}
		}
		lo, hi := 1.0, 5.0
		if c.Min != nil {
			lo = *c.Min
		}
		if c.Max != nil {
			hi = *c.Max
		}
		if (lo != 0 && lo != 1) || hi != math.Trunc(hi) || hi < 2 || hi > 10 || hi <= lo {
			return apperr.BadRequest("err.question_scale")
		}
		c.Low, c.High = strings.TrimSpace(c.Low), strings.TrimSpace(c.High)
		if utf8.RuneCountInString(c.Low) > maxLabel || utf8.RuneCountInString(c.High) > maxLabel || strings.ContainsAny(c.Low+c.High, "\r\n") {
			return apperr.BadRequest("err.question_scale")
		}
		c.Min, c.Max = &lo, &hi
		in.Config = c
	case "slider":
		if c == nil {
			c = &QuestionConfig{}
		}
		lo, hi, step := 0.0, 100.0, 1.0
		if c.Min != nil {
			lo = *c.Min
		}
		if c.Max != nil {
			hi = *c.Max
		}
		if c.Step != nil {
			step = *c.Step
		}
		for _, x := range []float64{lo, hi, step} {
			if math.IsNaN(x) || math.IsInf(x, 0) || math.Abs(x) > maxSlider {
				return apperr.BadRequest("err.question_slider")
			}
		}
		n := (hi - lo) / step
		if hi <= lo || step <= 0 || n > maxSteps || math.Abs(n-math.Round(n)) > 1e-9 {
			return apperr.BadRequest("err.question_slider")
		}
		c.Low, c.High = strings.TrimSpace(c.Low), strings.TrimSpace(c.High)
		if utf8.RuneCountInString(c.Low) > maxLabel || utf8.RuneCountInString(c.High) > maxLabel || strings.ContainsAny(c.Low+c.High, "\r\n") {
			return apperr.BadRequest("err.question_slider")
		}
		in.Config = &QuestionConfig{Min: &lo, Max: &hi, Step: &step, Low: c.Low, High: c.High}
	case "number":
		if c != nil {
			for _, x := range []*float64{c.Min, c.Max} {
				if x != nil && (math.IsNaN(*x) || math.Abs(*x) > maxNumber) {
					return apperr.BadRequest("err.question_number")
				}
			}
			if c.Min != nil && c.Max != nil && *c.Min > *c.Max {
				return apperr.BadRequest("err.question_number")
			}
			in.Config = &QuestionConfig{Min: c.Min, Max: c.Max}
			if c.Min == nil && c.Max == nil {
				in.Config = nil
			}
		}
	default:
		in.Config = nil
	}
	return nil
}

func configJSON(c *QuestionConfig) []byte {
	if c == nil {
		return nil
	}
	b, _ := json.Marshal(c)
	return b
}

// cleanValue checks a free answer for its question and returns it in its
// stored form ("" deletes the answer).
func cleanValue(it *Item, v string) (string, error) {
	if it.Kind == "text" || it.Kind == "textarea" {
		v = strings.TrimSpace(strings.ReplaceAll(v, "\r\n", "\n"))
		max := maxShortText
		if it.Kind == "textarea" {
			max = maxTextarea
		} else if strings.Contains(v, "\n") {
			return "", apperr.BadRequest("err.value_text")
		}
		if !utf8.ValidString(v) || utf8.RuneCountInString(v) > max {
			return "", apperr.BadRequest("err.value_text")
		}
		return v, nil
	}
	v = strings.TrimSpace(v)
	if v == "" {
		return "", nil
	}
	switch it.Kind {
	case "date":
		d, err := time.Parse("2006-01-02", v)
		if err != nil || d.Year() < 1000 || d.Year() > 9999 {
			return "", apperr.BadRequest("err.value_date")
		}
		return d.Format("2006-01-02"), nil
	case "number", "scale", "slider":
		f, err := strconv.ParseFloat(strings.Replace(v, ",", ".", 1), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || math.Abs(f) > maxNumber {
			return "", apperr.BadRequest("err.value_number")
		}
		c := it.Config
		if it.Kind == "scale" && f != math.Trunc(f) {
			return "", apperr.BadRequest("err.value_number")
		}
		if c != nil && ((c.Min != nil && f < *c.Min) || (c.Max != nil && f > *c.Max)) {
			return "", apperr.BadRequest("err.value_range")
		}
		if it.Kind == "slider" && c != nil && c.Min != nil && c.Step != nil { // on a step of the slider
			k := (f - *c.Min) / *c.Step
			if math.Abs(k-math.Round(k)) > 1e-6 {
				return "", apperr.BadRequest("err.value_range")
			}
			f = *c.Min + math.Round(k)**c.Step
			f = math.Round(f*1e9) / 1e9
		}
		return strconv.FormatFloat(f, 'f', -1, 64), nil
	}
	return "", apperr.BadRequest("err.answer")
}

// Respond stores (or with "" removes) the caller's free answer to a
// question of a questionnaire.
func (s *Service) Respond(ctx context.Context, p *auth.Principal, pid string, id int64, value string) error {
	if p == nil {
		return apperr.Unauthorized("err.login_needed")
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		_, it, err := s.itemFor(ctx, tx, p, pid, id)
		if err != nil {
			return err
		}
		if !valueKind(it.Kind) {
			return apperr.BadRequest("err.answer")
		}
		if !it.MayCheck {
			return apperr.Forbidden("err.forbidden")
		}
		v, err := cleanValue(it, value)
		if err != nil {
			return err
		}
		if v == "" {
			_, err = tx.Exec(ctx, `DELETE FROM item_responses WHERE item_id=$1 AND user_id=$2`, id, p.UserID)
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO item_responses (item_id, user_id, value) VALUES ($1,$2,$3)
			ON CONFLICT (item_id, user_id) DO UPDATE SET value=EXCLUDED.value, at=now()`, id, p.UserID, v)
		return err
	})
}

// kindChangeAllowed: a question that already has answers keeps the way
// they are stored (choice or value) and, for values, its kind.
func kindChangeAllowed(ctx context.Context, tx pgx.Tx, id int64, from, to string) (bool, error) {
	if from == to || (choiceKind(from) && choiceKind(to) && from != "yesno" && to != "yesno") {
		return true, nil
	}
	var used bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM item_marks WHERE item_id=$1) OR EXISTS (SELECT 1 FROM item_responses WHERE item_id=$1)`, id).Scan(&used)
	return !used, err
}
