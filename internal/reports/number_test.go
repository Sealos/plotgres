package reports

import "testing"

func TestNumbers(t *testing.T) {
	two, none := 2, 0
	for _, test := range []struct {
		style      numberStyle
		text, want string
	}{
		{numberStyle{}, "1234567.890", "1,234,567.890"},
		{numberStyle{}, "-1234", "-1,234"},
		{numberStyle{}, "999", "999"},
		{numberStyle{}, "9007199254740993", "9,007,199,254,740,993"},
		{numberStyle{}, "1.5e-07", "0.00000015"},
		{numberStyle{}, "3e+20", "300,000,000,000,000,000,000"},
		{numberStyle{}, "NaN", "NaN"},
		{numberStyle{}, "1e999999", "1e999999"},
		{numberStyle{fromFiveDigits: true}, "2026", "2026"},
		{numberStyle{fromFiveDigits: true}, "12026", "12,026"},
		{numberStyle{kind: "plain"}, "12026", "12026"},
		{numberStyle{decimals: &two, prefix: "€"}, "-1234.565", "-€1,234.57"},
		{numberStyle{decimals: &none}, "-0.4", "0"},
		{numberStyle{decimals: &none, suffix: " kg"}, "0.5", "1 kg"},
		{numberStyle{kind: "percent"}, "0.12345", "12.35%"},
		{numberStyle{kind: "percent"}, "0.5", "50%"},
		{numberStyle{kind: "compact"}, "1234567", "1.23M"},
		{numberStyle{kind: "compact"}, "999999", "1M"},
		{numberStyle{kind: "compact"}, "0.012345", "0.0123"},
		{numberStyle{kind: "compact"}, "0", "0"},
		{numberStyle{kind: "compact"}, "-1500", "-1.5K"},
		{numberStyle{kind: "compact", decimals: &two}, "1500", "1.50K"},
	} {
		if got := test.style.write(test.text); got != test.want {
			t.Errorf("%+v writes %s as %s, want %s", test.style, test.text, got, test.want)
		}
	}
}

func TestChanges(t *testing.T) {
	for _, test := range []struct{ now, before, want string }{
		{"55", "50", "+5 (+10%) from 50"},
		{"45.5", "50", "-4.5 (-9%) from 50"},
		{"5", "-10", "+15 (+150%) from -10"},
		{"5", "0", "+5 from 0"},
		{"5", "5", "0 from 5"},
		{"NaN", "5", ""},
	} {
		if got := (numberStyle{}).change(test.now, test.before); got != test.want {
			t.Errorf("from %s to %s is %q, want %q", test.before, test.now, got, test.want)
		}
	}
}

func TestReferences(t *testing.T) {
	for name, want := range map[string]bool{"order_id": true, "orderID": true, "year": true, "no": true, "casino": false, "amount_paid": false, "sales_per_year": false, "highestBid": false} {
		if got := isReference(name); got != want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
