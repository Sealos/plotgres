//go:build integration

package main

import (
	"encoding/json"
	"io"
	"mime/quotedprintable"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/testslack"
	"github.com/Sealos/plotgres/internal/testsmtp"
)

func TestReportsHavePicturesOfCharts(t *testing.T) {
	t.Parallel()
	mail, workspace := (&testsmtp.Server{}).Start(t), new(testslack.Server).Start(t)
	a := newAPI(t, withMail(mail))
	a.useSlack(workspace)
	a.admin.send("PUT", "/api/slack", viaToken()).want(http.StatusOK)
	connection, forbidden := a.connection(), a.connection("name", "Forbidden", "forbid_stored_results", true)
	owner := a.person("Owner", server.RoleViewer)
	a.grant(connection, owner, access.View)
	a.grant(forbidden, owner, access.View)
	const months = "SELECT d::date AS month, city, extract(month FROM d)::int * n AS orders FROM generate_series('2026-01-01'::date, '2026-06-01', '1 month') d, (VALUES ('Rome', 1), ('Bern', 2)) c (city, n) ORDER BY 1, 2"
	line := object{"type": "line", "x_column": "month", "group_column": "city", "series": []object{{"column": "orders"}}}
	hidden := with(line, "columns", []object{{"column": "city", "hidden": true}})
	pie := func(names string) string {
		return "SELECT * FROM (VALUES " + names + ") v (name, amount)"
	}
	slices := object{"type": "pie", "x_column": "name", "series": []object{{"column": "amount"}}}
	board := a.dashboard(
		at0(cardFor(a.question(connection, months, "name", "Orders of each city", "visualization", line)), 0),
		at0(cardFor(a.question(connection, months, "name", "Without the city", "visualization", hidden)), 4),
		at0(cardFor(a.question(connection, pie("('Rome', 3), ('Bern', 1)"), "name", "Shares", "visualization", slices)), 8),
		at0(cardFor(a.question(connection, pie("('東京', 3), ('Bern', 1)"), "name", "Other letters", "visualization", slices)), 12),
		at0(cardFor(a.question(forbidden, pie("('Kept', 3)"), "name", "Not to be stored", "visualization", slices)), 16),
	)
	both := append(to("bo@example.com"), object{"channel": "slack", "recipient": "#sales"})
	id := owner.report(board["id"], weekly("destinations", both))

	var preview struct{ HTML, Text string }
	if err := json.Unmarshal([]byte(owner.send("POST", "/api/dashboards/"+board["id"].(string)+"/reports/preview", weekly("destinations", to())).want(http.StatusOK).body), &preview); err != nil {
		t.Fatal(err)
	}
	described := regexp.MustCompile(` alt="([^."]+)\. ([^"]*)"`)
	check := func(what, page string) {
		t.Helper()
		var names []string
		for _, match := range described.FindAllStringSubmatch(page, -1) {
			names = append(names, match[1])
		}
		if got := strings.Join(names, ", "); got != "Orders of each city, Shares" {
			t.Errorf("%s has pictures of %q", what, got)
		}
		wantTexts(t, what, page, []string{"Line chart of Bern, Rome by month, with 6 points.", "Rome 75%, Bern 25%.", "Other letters", "東京"}, []string{"Kept", "city</th>"})
	}
	check("the preview", strings.Replace(preview.HTML, ">city</th>", ">city", 1)) // Only the table of the first card has it.
	if strings.Count(preview.HTML, `src="data:image/png;base64,iVBOR`) != 2 || strings.Count(preview.HTML, "src=") != 2 {
		t.Error("the preview does not show the pictures")
	}

	a.deliver(id)
	if stored := scan[string](t, a.metadata, "SELECT string_agg(encode(data, 'escape'), '') FROM plotgres.report_contents"); a.contents() != 6 || strings.Contains(stored, "PNG") || strings.Contains(stored, "IDAT") {
		t.Errorf("%d parts, with a picture that everybody can read", a.contents())
	}
	a.post()
	a.awaitSent()
	if a.contents() != 0 {
		t.Error("the pictures are still stored")
	}
	message := strings.ReplaceAll(mail.Messages()[0].Content, "\r", "")
	_, page, _ := strings.Cut(message, "Content-Type: text/html")
	_, page, _ = strings.Cut(page, "\n\n")
	page, _, _ = strings.Cut(page, "\n--")
	decoded, err := io.ReadAll(quotedprintable.NewReader(strings.NewReader(page)))
	if err != nil {
		t.Fatal(err)
	}
	content := string(decoded)
	check("the email", strings.Replace(content, ">city</th>", ">city", 1))
	addresses := regexp.MustCompile(`src="cid:([^"]+)"`).FindAllStringSubmatch(content, -1)
	if len(addresses) != 2 || strings.Count(content, "src=") != 2 {
		t.Fatalf("pictures at %v", addresses)
	}
	for _, address := range addresses {
		if strings.Count(message, "Content-Id: <"+address[1]+">") != 1 {
			t.Errorf("the message does not have %s", address[1])
		}
	}
	if sent := workspace.Requests(); len(sent) != 1 || strings.Contains(sent[0].Body, "png") || strings.Contains(sent[0].Body, "Line chart of") {
		t.Errorf("Slack got %v", sent)
	}

	// Without an address of email, nothing is drawn.
	id = owner.report(board["id"], weekly("name", "Only Slack", "destinations", both[1:]))
	a.deliver(id)
	if size := scan[int](t, a.metadata, "SELECT coalesce(max(length(data)), 0) FROM plotgres.report_contents p JOIN plotgres.report_runs r ON r.id = p.run_id WHERE r.report_id = $1", id); size == 0 || size > 3000 {
		t.Errorf("a part for Slack has %d bytes", size)
	}
}
