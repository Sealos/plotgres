package runs

import (
	"context"
	"mime"
	"net/http"

	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/xlsx"
)

// fileInput is what an export takes beside a run.
type fileInput struct {
	// Format is csv, also if it is empty, or xlsx.
	Format string `json:"format"`
	// Columns are the settings of the table on the screen, for a file of Excel. Without them, a saved question
	// has its own.
	Columns *[]questions.Column `json:"columns"`
}

func (in fileInput) apply(j *job) error {
	switch in.Format {
	case "", "csv":
	case "xlsx":
		j.excel = true
	default:
		return server.Invalid("invalid_format", "The format of a file must be csv or xlsx.")
	}
	if in.Columns == nil {
		return nil
	}
	shown := questions.Visualization{Type: questions.Table, Columns: *in.Columns}
	if err := shown.CheckTable(); err != nil {
		return err
	}
	j.visualization.Columns = shown.Columns
	return nil
}

func (s *Service) exportExcel(w http.ResponseWriter, r *http.Request, j job) {
	timeZone, err := s.timeZoneOf(r.Context(), j.connectionID)
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	b := newBatches(w).within(r.Context())
	defer b.end()
	j.export, j.exact = true, true
	start := func() output { return &excel{w: w, r: r, batches: b, job: j, timeZone: timeZone} }
	if s.deliverStored(w, r, &j, start) {
		return
	}
	s.run(w, r, j, b, start())
}

// excel exports a result as a workbook, with the columns of the table: hidden ones are left out. For the names
// and the columns as the query has them there are CSV files.
type excel struct {
	w        http.ResponseWriter
	r        *http.Request
	batches  *batches
	job      job
	timeZone string

	book  *xlsx.Writer
	shown []questions.Shown
	row   [][]byte // used again for the next one
}

// Write is for the workbook.
func (o *excel) Write(part []byte) (int, error) {
	err := o.batches.add(true, func(b []byte, spill spill) []byte { return spill(append(b, part...)) })
	return len(part), err
}

func (o *excel) begin(executionID string) {
	if executionID != "" { // A stored result has none.
		o.w.Header().Set(executionHeader, executionID)
	}
}

func (o *excel) tell(state) {} // As for a CSV file.

func (o *excel) Columns(ctx context.Context, columns []query.Column) (err error) {
	o.batches.watch(ctx)
	h := o.w.Header()
	h.Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": safeName(o.job.name) + ".xlsx"}))
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	columns = o.job.titled(columns)
	o.shown = o.job.visualization.Arrange(namesOf(columns))
	described := make([]xlsx.Column, len(o.shown))
	for i, c := range o.shown {
		column := columns[c.Position]
		described[i] = xlsx.Column{Heading: column.Heading(), Type: column.Type}
		if column.Period == "month" || column.Period == "year" {
			described[i].Dates = column.Period
		}
		if own := c.Settings; own != nil {
			d := &described[i]
			d.Numbers, d.Decimals, d.Prefix, d.Suffix = own.NumberStyle, own.Decimals, own.NumberPrefix, own.NumberSuffix
			if own.Label != "" {
				d.Heading = own.Label
			}
			if own.DateStyle != "auto" {
				d.Dates = own.DateStyle
			}
			if own.Width != nil {
				d.Width = *own.Width
			}
		}
	}
	o.book, err = xlsx.New(o, described, o.timeZone)
	return err
}

func (o *excel) Row(_ context.Context, values [][]byte) error {
	o.row = o.row[:0]
	for _, c := range o.shown {
		o.row = append(o.row, values[c.Position])
	}
	return o.book.Row(o.row)
}

// end is that of a CSV file. A workbook that is cut off has no list of its parts, so nothing opens it.
func (o *excel) end(summary query.Summary, failed *failure) {
	o.batches.end()
	if failed != nil {
		if o.book == nil {
			server.WriteError(o.w, o.r, failed.status, failed.Code, failed.Message)
			return
		}
		panic(http.ErrAbortHandler)
	}
	if o.book == nil && o.Columns(o.r.Context(), nil) != nil { // A statement without columns.
		return
	}
	if summary.Truncation != query.Complete && o.book.Notice(truncationNotice(summary)) != nil {
		return
	}
	if o.book.Close() == nil {
		o.batches.finish()
	}
}
