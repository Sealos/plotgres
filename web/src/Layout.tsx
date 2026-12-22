import { Link, Outlet } from "react-router";

export function Layout() {
  return (
    <>
      <header className="app-header">
        <Link to="/" className="app-name">
          Plotgres
        </Link>
      </header>
      <main className="app-main">
        <Outlet />
      </main>
    </>
  );
}
