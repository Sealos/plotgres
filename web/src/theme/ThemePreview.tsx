import { useMemo } from "react";

import { cx } from "../ui/cx";
import { canChangeColors } from "./colors";
import { variablesOf } from "./derive";
import styles from "./ThemePreview.module.css";
import { readyThemes, type Theme } from "./themes";

/**
 * Gives a part of a page the colours of a theme. Those of Butter are the ones of tokens.css. The same element has to
 * say whether it is light or dark: the build writes light-dark() for older browsers in a way that decides it there.
 */
function usePart(theme: Theme) {
  const style = useMemo(
    () => (theme === readyThemes.butter || !canChangeColors() ? undefined : variablesOf(theme)),
    [theme],
  );
  return { "data-theme-colors": true, style };
}

/** A theme as a small picture, light at the left and dark at the right. */
export function ThemeThumbnail({ theme }: { theme: Theme }) {
  const part = usePart(theme);
  return (
    <span aria-hidden="true" className={styles.thumbnail}>
      {(["light", "dark"] as const).map((mode) => (
        <span key={mode} data-mode={mode} className={styles.small} {...part}>
          <span className={styles.rail}>
            <span className={styles.current} />
          </span>
          <span className={styles.sheet}>
            <span className={styles.line} />
            <span className={styles.muted} />
            <span className={styles.fill} />
          </span>
        </span>
      ))}
    </span>
  );
}

/** A theme as a page of Plotgres would have it, in light and dark, while somebody changes it. */
export function ThemePreview({ theme }: { theme: Theme }) {
  const part = usePart(theme);
  return (
    <div role="img" aria-label="Preview of the theme, light and dark" className={styles.preview}>
      {(["light", "dark"] as const).map((mode) => (
        <div key={mode} data-mode={mode} className={styles.page} {...part}>
          <div className={styles.rail}>
            <span className={styles.current} />
            <span className={styles.icon} />
            <span className={styles.icon} />
          </div>
          <div className={styles.list}>
            <span className={styles.selected}>Sales</span>
            <span>Orders</span>
            <span>Stock</span>
          </div>
          <div className={styles.sheet}>
            <strong>Sales</strong>
            <span className={styles.note}>By month, in euros</span>
            <span className={styles.bars}>
              {[45, 70, 55, 90].map((height, index) => (
                <span
                  key={height}
                  style={{ height: `${String(height)}%`, background: `var(--chart-${String(index + 1)})` }}
                />
              ))}
            </span>
            <span className={styles.link}>All orders</span>
            <span className={styles.buttons}>
              <span className={cx(styles.button, styles.primary)}>Save</span>
              <span className={styles.button}>Cancel</span>
            </span>
            <span className={styles.warning}>Two orders are late</span>
          </div>
        </div>
      ))}
    </div>
  );
}
