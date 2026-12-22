import type { RouteObject } from "react-router";

import { NotFoundPage } from "./pages/NotFoundPage";
import { PlainLayout } from "./pages/PlainLayout";
import { StatusPage } from "./pages/StatusPage";

// Constant at build time, so production builds contain neither the route nor the
// files behind it. The mode "gallery" builds them to check the compiled result.
const gallery: RouteObject[] =
  import.meta.env.DEV || import.meta.env.MODE === "gallery"
    ? // The other paths show the shell with a current item, until real screens
      // take them: those come first in the list below.
      ["/gallery/*", "/dashboards", "/questions", "/connections"].map((path) => ({
        path,
        lazy: async () => ({ Component: (await import("./gallery/Gallery")).Gallery }),
        HydrateFallback: () => null,
      }))
    : [];

export const routes: RouteObject[] = [
  {
    element: <PlainLayout />,
    children: [
      { index: true, element: <StatusPage /> },
      { path: "*", element: <NotFoundPage /> },
    ],
  },
  ...gallery,
];
