package alerts

import (
	"net/http"

	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/jobs"
	"github.com/Sealos/plotgres/internal/server"
)

// Alert is one for programs, as its owner sees it.
type Alert = body

// Repetition is how often its person is told.
type Repetition = repetition

// Draft is an alert that a program makes. It tells nobody but its person: a model can be led by what it reads, and an
// alert to somebody else would be a way to send data out of Plotgres, again and again, also after the token has ended.
type Draft struct {
	Name      string
	Condition Condition
	Schedule  jobs.Schedule
	Repeat    Repetition
	// ByEmail sends an email to the address of the account. Without it, the alert is only shown in Plotgres.
	ByEmail bool
	// WithValue is whether the email has the value that was compared.
	WithValue bool
}

// Create makes an alert on a question for the person who sent the request. The identifier is canonical, see
// access.ParseID, here and below.
func (s *Service) Create(r *http.Request, questionID string, d Draft) (Alert, error) {
	user := server.CurrentUser(r.Context())
	if user.IsService() {
		return Alert{}, server.ErrPersonRequired("An alert")
	}
	in := input{Name: d.Name, Condition: d.Condition, Schedule: d.Schedule, Repeat: d.Repeat, Include: inclusion{Question: true, Condition: true, Value: d.WithValue}}
	if d.ByEmail {
		in.Destinations = []destination{{Channel: delivery.Email, Recipient: user.Email}}
	}
	if err := s.validate(r.Context(), &in); err != nil {
		return Alert{}, err
	}
	return s.create(r, questionID, &in)
}

// OnQuestion returns the alerts of the person who sent the request on a question.
func (s *Service) OnQuestion(r *http.Request, questionID string) ([]Alert, error) {
	found, err := s.onQuestion(r, questionID)
	return found.Alerts, err
}
