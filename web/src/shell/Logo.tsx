import styles from "./Logo.module.css";

/** A chart as the top layer of a database. The same drawing as public/icon.svg. */
export function Logo({ size = 26 }: { size?: number }) {
  return (
    <span className={styles.logo}>
      <svg width={size} height={size} viewBox="0 0 64 64" aria-hidden="true">
        <rect width="64" height="64" rx="14" className={styles.tile} />
        <g className={styles.drawing} strokeWidth="4" strokeLinejoin="round">
          <path d="M11 29 23 14l9 9 9-12 12 18-21 9z" />
          <path d="m11 40 21 9.2L53 40v4.7l-21 9.1-21-9.1z" />
        </g>
      </svg>
      <span>Plotgres</span>
    </span>
  );
}
