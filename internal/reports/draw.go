//go:build !js

package reports

import (
	"context"
	"errors"
	"log/slog"

	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/pictures"
	"github.com/Sealos/plotgres/internal/query"
)

// draw adds a picture to the section of a chart, if there can be one. Without it, the section is as it is for channels that have no
// pictures. So nothing that goes wrong here stops the report.
func (c *collection) draw(section *delivery.Section, t *table, title, cardID string, summary query.Summary) {
	if t.plan == nil || section.Table == nil && len(section.Figures) == 0 {
		return
	}
	select { // One at a time, because each needs a few megabytes.
	case c.drawings <- struct{}{}:
		defer func() { <-c.drawings }()
	case <-c.r.Context().Done():
		return
	}
	ctx, cancel := context.WithTimeout(c.r.Context(), maxDrawing)
	defer cancel()
	picture, err := safely(func() (*delivery.Picture, error) { return t.picture(ctx, title, summary) })
	switch {
	case errors.Is(err, pictures.ErrLetters), errors.Is(err, pictures.ErrRoom):
	case err != nil:
		if c.r.Context().Err() == nil {
			c.logger.LogAttrs(c.r.Context(), slog.LevelError, "a chart of a report has no picture", slog.String("card_id", cardID), slog.Any("error", err))
		}
	case picture != nil && weightOf(picture) <= min(maxPicture, maxPictures-c.pictures):
		section.Picture = picture
	}
}
