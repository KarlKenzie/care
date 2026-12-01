// api_clinic.go — buhat sa Clinic (students/medical records) ug sa SQRT (rescue reports).
package main

import (
	"database/sql"
	"fmt"
	"regexp"
	"strings"
)

var studentIDRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9\-]{2,19}$`)

// StudentForm — ang gi-limpyo nga datos gikan sa student form.
type StudentForm struct {
	First, Last, Prog, Block, Year string
	Allergies, Conditions          string
	Treatments, Contact            string
}

// readStudentForm — basahon ug susihon ang student form gikan sa browser.
func readStudentForm(b map[string]any) (*StudentForm, error) {
	first := collapseSpaces(clean(b["first"], 80))
	last := collapseSpaces(clean(b["last"], 80))
	if first == "" || last == "" {
		return nil, apiErr(400, "First and last name are required.")
	}
	if pr := nameProblem(first, "First name"); pr != "" {
		return nil, apiErr(400, pr)
	}
	if pr := nameProblem(last, "Last name"); pr != "" {
		return nil, apiErr(400, pr)
	}

	prog, block, year := asString(b["prog"]), asString(b["block"]), asString(b["year"])
	if !contains(programs, prog) {
		return nil, apiErr(400, "Choose a program.")
	}
	if !contains(blocks, block) {
		return nil, apiErr(400, "Choose a block.")
	}
	if !contains(years, year) {
		return nil, apiErr(400, "Choose a year level.")
	}

	contact := clean(b["contact"], 40)
	if pr := phoneProblem(contact); pr != "" {
		return nil, apiErr(400, pr)
	}

	f := &StudentForm{
		First: first, Last: last, Prog: prog, Block: block, Year: year,
		Allergies:  clean(b["allergies"], 1000),
		Conditions: clean(b["conditions"], 1000),
		Treatments: clean(b["treatments"], 1000),
		Contact:    contact,
	}
	if f.Allergies == "" {
		f.Allergies = "None recorded"
	}
	if f.Conditions == "" {
		f.Conditions = "None recorded"
	}
	if f.Treatments == "" {
		f.Treatments = "—"
	}
	return f, nil
}

// apiCreateStudent — dugangan og bag-ong student record.
func apiCreateStudent(ctx *Ctx, p Params) (int, any, error) {
	b := ctx.Body
	me := ctx.Account
	sid := clean(b["id"], 20)

	var missing []string
	if clean(b["first"], 200) == "" {
		missing = append(missing, "First name")
	}
	if clean(b["last"], 200) == "" {
		missing = append(missing, "Last name")
	}
	if sid == "" {
		missing = append(missing, "Student ID")
	}
	if len(missing) > 0 {
		return 0, nil, apiErr(400, "Missing: "+strings.Join(missing, ", "))
	}
	if !studentIDRe.MatchString(sid) {
		return 0, nil, apiErr(400, "Student ID may contain only letters, numbers and dashes (3–20 characters).")
	}
	f, err := readStudentForm(b)
	if err != nil {
		return 0, nil, err
	}

	err = withTx(func(tx *sql.Tx) error {
		exists, err := rowExists(tx, "SELECT 1 FROM students WHERE id=$1", sid)
		if err != nil {
			return err
		}
		if exists {
			return apiErr(409, "That student ID already exists. Open the existing record instead.")
		}
		_, err = tx.Exec("INSERT INTO students(id,first,last,prog,block,year,allergies,conditions,treatments,contact,updated) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)",
			sid, f.First, f.Last, f.Prog, f.Block, f.Year, f.Allergies, f.Conditions, f.Treatments, f.Contact, stamp())
		if err != nil {
			return err
		}
		return addLog(tx, me.Name, me.Role, "Added student record", fmt.Sprintf("%s %s — %s", f.First, f.Last, sid), true)
	})
	if err != nil {
		if isIntegrityError(err) {
			return 0, nil, apiErr(409, "That student ID already exists. Open the existing record instead.")
		}
		return 0, nil, err
	}

	s, err := findStudent(db, "id=$1", sid)
	if err != nil {
		return 0, nil, err
	}
	if s == nil {
		return 0, nil, apiErr(404, "Student record not found.")
	}
	return 201, map[string]any{"student": pubStudent(s)}, nil
}

// apiUpdateStudent — usbon ang medical record sa estudyante.
func apiUpdateStudent(ctx *Ctx, p Params) (int, any, error) {
	me := ctx.Account
	sid := p["sid"]
	f, err := readStudentForm(ctx.Body)
	if err != nil {
		return 0, nil, err
	}

	err = withTx(func(tx *sql.Tx) error {
		s, err := findStudent(tx, "id=$1", sid)
		if err != nil {
			return err
		}
		if s == nil {
			return apiErr(404, "Student record not found.")
		}
		_, err = tx.Exec("UPDATE students SET first=$1,last=$2,prog=$3,block=$4,year=$5,allergies=$6,conditions=$7,treatments=$8,contact=$9,updated=$10 WHERE id=$11",
			f.First, f.Last, f.Prog, f.Block, f.Year, f.Allergies, f.Conditions, f.Treatments, f.Contact, stamp(), s.ID)
		if err != nil {
			return err
		}
		return addLog(tx, me.Name, me.Role, "Updated medical record", fmt.Sprintf("%s %s — %s", f.First, f.Last, s.ID), true)
	})
	if err != nil {
		return 0, nil, err
	}

	s, err := findStudent(db, "id=$1", sid)
	if err != nil {
		return 0, nil, err
	}
	if s == nil {
		return 0, nil, apiErr(404, "Student record not found.")
	}
	return 200, map[string]any{"student": pubStudent(s)}, nil
}

// apiCreateReport — ang SQRT mo-submit og rescue report.
func apiCreateReport(ctx *Ctx, p Params) (int, any, error) {
	b := ctx.Body
	me := ctx.Account

	sid := clean(b["sid"], 20)
	place := clean(b["place"], 300)
	reason := clean(b["reason"], 300)
	symptoms := clean(b["symptoms"], 2000)
	actions := clean(b["actions"], 2000)

	var missing []string
	if sid == "" {
		missing = append(missing, "Student")
	}
	if place == "" {
		missing = append(missing, "Location")
	}
	if reason == "" {
		missing = append(missing, "Reason for rescue")
	}
	if symptoms == "" {
		missing = append(missing, "Observed condition / symptoms")
	}
	if actions == "" {
		missing = append(missing, "Actions taken")
	}
	if len(missing) > 0 {
		return 0, nil, apiErr(400, "Missing: "+strings.Join(missing, ", "))
	}

	referred := asString(b["referred"])
	if referred != "Yes" && referred != "No" {
		referred = "Yes"
	}
	when := clean(b["when"], 40)
	if when == "" {
		when = stamp()
	}
	response := clean(b["response"], 2000)
	if response == "" {
		response = "—"
	}
	notes := clean(b["notes"], 2000)
	by := fmt.Sprintf("%s (%s)", me.Name, me.IDNo.String)

	unlock := locks.Lock(fmt.Sprintf("report:%d", me.N))
	defer unlock()

	var report *Report
	duplicate := false
	err := withTx(func(tx *sql.Tx) error {
		s, err := findStudent(tx, "id=$1", sid)
		if err != nil {
			return err
		}
		if s == nil {
			return apiErr(400, "Choose a student from the records.")
		}

		// proteksyon sa doble nga click: parehas nga report sa parehas nga tawo sulod sa 30 segundos = parehas nga report
		dup, err := findReport(tx, "by_n=$1 AND sid=$2 AND place=$3 AND reason=$4 AND symptoms=$5 AND actions=$6 AND t>$7 ORDER BY n DESC LIMIT 1",
			me.N, s.ID, place, reason, symptoms, actions, nowMs()-30000)
		if err != nil {
			return err
		}
		if dup != nil {
			report = dup
			duplicate = true
			return nil
		}

		var n int
		err = tx.QueryRow("INSERT INTO reports(sid,when_txt,place,reason,symptoms,actions,response,referred,notes,t,by_txt,by_n,status)"+
			" VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13) RETURNING n",
			s.ID, when, place, reason, symptoms, actions, response, referred, notes, nowMs(), by, me.N, "Pending Clinic Review").Scan(&n)
		if err != nil {
			return err
		}
		if err = addLog(tx, me.Name, me.Role, "Submitted rescue report", fmt.Sprintf("%s %s — %s", s.First, s.Last, s.ID), true); err != nil {
			return err
		}
		report, err = findReport(tx, "n=$1", n)
		return err
	})
	if err != nil {
		return 0, nil, err
	}
	if report == nil {
		return 0, nil, apiErr(404, "Report not found.")
	}
	if duplicate {
		return 200, map[string]any{"report": pubReport(report), "duplicate": true}, nil
	}
	return 201, map[string]any{"report": pubReport(report)}, nil
}

// apiAssessReport — ang clinic mosulat og assessment; ang report mahimong "Resolved".
func apiAssessReport(ctx *Ctx, p Params) (int, any, error) {
	rn, err := idToN(p["id"], "RR-")
	if err != nil {
		return 0, nil, err
	}
	me := ctx.Account
	text := clean(ctx.Body["text"], 3000)
	if text == "" {
		return 0, nil, apiErr(400, "Assessment is empty. Write your findings first.")
	}

	err = withTx(func(tx *sql.Tx) error {
		r, err := findReport(tx, "n=$1", rn)
		if err != nil {
			return err
		}
		if r == nil {
			return apiErr(404, "Report not found.")
		}
		if r.Assessment.Valid && r.Assessment.String != "" {
			return apiErr(409, "This report already has an assessment.")
		}
		s, err := findStudent(tx, "id=$1", r.SID)
		if err != nil {
			return err
		}
		if s == nil {
			return apiErr(404, "Student record not found.")
		}
		_, err = tx.Exec("UPDATE reports SET assessment=$1, assessed_by=$2, assessed_at=$3, status='Resolved' WHERE n=$4",
			text, fmt.Sprintf("%s (%s)", me.Name, me.IDNo.String), stamp(), rn)
		if err != nil {
			return err
		}
		return addLog(tx, me.Name, me.Role, "Added clinic assessment", fmt.Sprintf("%s %s — %s", s.First, s.Last, s.ID), true)
	})
	if err != nil {
		return 0, nil, err
	}

	r, err := findReport(db, "n=$1", rn)
	if err != nil {
		return 0, nil, err
	}
	if r == nil {
		return 0, nil, apiErr(404, "Report not found.")
	}
	return 200, map[string]any{"report": pubReport(r)}, nil
}

// apiResolveReport — i-markahan nga resolved ang report (walay assessment).
func apiResolveReport(ctx *Ctx, p Params) (int, any, error) {
	rn, err := idToN(p["id"], "RR-")
	if err != nil {
		return 0, nil, err
	}
	me := ctx.Account

	err = withTx(func(tx *sql.Tx) error {
		r, err := findReport(tx, "n=$1", rn)
		if err != nil {
			return err
		}
		if r == nil {
			return apiErr(404, "Report not found.")
		}
		if r.Status == "Resolved" { // balik-balik nga click: usa ka pagbag-o, usa ka log
			return nil
		}
		s, err := findStudent(tx, "id=$1", r.SID)
		if err != nil {
			return err
		}
		if s == nil {
			return apiErr(404, "Student record not found.")
		}
		if _, err = tx.Exec("UPDATE reports SET status='Resolved' WHERE n=$1", rn); err != nil {
			return err
		}
		return addLog(tx, me.Name, me.Role, "Marked report resolved", fmt.Sprintf("%s %s — %s", s.First, s.Last, s.ID), true)
	})
	if err != nil {
		return 0, nil, err
	}

	r, err := findReport(db, "n=$1", rn)
	if err != nil {
		return 0, nil, err
	}
	if r == nil {
		return 0, nil, apiErr(404, "Report not found.")
	}
	return 200, map[string]any{"report": pubReport(r)}, nil
}
