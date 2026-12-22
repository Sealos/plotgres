import { Link, Outlet } from "react-router";

import { Logo } from "../shell/Logo";
import styles from "./PlainLayout.module.css";

/** The frame of pages that need no user. */
export function PlainLayout() {
  return (
    <>
      <header className={styles.header}>
        <Link to="/" className={styles.home}>
          <Logo />
        </Link>
      </header>
      <main className={styles.main}>
        <Outlet />
      </main>
    </>
  );
}
