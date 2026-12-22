import styles from "./Logo.module.css";

/** A P drawn as a plot: its stem is the y axis, its bowl the curve. */
export function Logo({ size = 24 }: { size?: number }) {
  return (
    <span className={styles.logo}>
      <svg width={size} height={size} viewBox="0 0 24 24" fill="none" strokeWidth="2.25" aria-hidden="true">
        <path d="M7 1.5v21M1.5 18h21M7 4h6.5a5 5 0 0 1 0 10H7" stroke="currentColor" />
        <circle cx="18.5" cy="9" r="2.75" className={styles.point} />
      </svg>
      Plotgres
    </span>
  );
}
