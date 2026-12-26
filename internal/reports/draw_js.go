package reports

import (
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/query"
)

// draw does nothing: the demo in the browser cannot send email, which is what the pictures are for. So the linker leaves
// out the code that draws, its font and the shapes of the countries.
func (*collection) draw(*delivery.Section, *table, string, string, query.Summary) {}
