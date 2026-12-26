import { redirect, type RouteObject } from "react-router";

import { LoadFailure, Opening, Root } from "./app/Root";
import { type RouteHandle, SignedInLayout } from "./SignedInLayout";
import { ConnectionsPage } from "./connections/ConnectionsPage";
import { DashboardsPage } from "./dashboards/DashboardsPage";
import { NotFoundPage } from "./pages/NotFoundPage";
import { PlainLayout } from "./pages/PlainLayout";
import { StatusPage } from "./pages/StatusPage";
import { askWhoIsSignedIn } from "./session/account";
import { ChoosePasswordPage } from "./session/ChoosePasswordPage";
import { ForgotPasswordPage } from "./session/ForgotPasswordPage";
import { ProviderCallbackPage, ProviderStartPage } from "./session/ProviderPages";
import { QuestionsPage } from "./questions/QuestionsPage";
import { keepRequest } from "./tokens/request";

// Constant at build time, so production builds contain neither the route nor the
// files behind it. The mode "gallery" builds them to check the compiled result.
const gallery: RouteObject[] =
  import.meta.env.DEV || import.meta.env.MODE === "gallery"
    ? [
        {
          path: "/gallery/*",
          lazy: async () => ({ Component: (await import("./gallery/Gallery")).Gallery }),
          HydrateFallback: () => null,
        },
      ]
    : [];

const workspace: RouteHandle = { layout: "workspace" };

// The lists are part of the first load. What needs the editor, charts or forms is not.
export const routes: RouteObject[] = [
  ...gallery,
  // Needs no session, so that it also works when signing in does not.
  { path: "/status", element: <PlainLayout />, children: [{ index: true, element: <StatusPage /> }] },
  // For people who cannot sign in yet, whoever is signed in at this browser.
  { path: "/choose-password", element: <ChoosePasswordPage /> },
  { path: "/forgot-password", element: <ForgotPasswordPage /> },
  { path: "/sign-in/:provider", element: <ProviderStartPage /> },
  // Registered at each provider, so it never changes.
  { path: "/sign-in/:provider/callback", element: <ProviderCallbackPage /> },
  {
    element: <Root />,
    loader: askWhoIsSignedIn,
    // The session gate asks again whenever it has to.
    shouldRevalidate: () => false,
    errorElement: <LoadFailure />,
    HydrateFallback: Opening,
    children: [
      // Where applications send people. Without the navigation, because there is one thing to decide.
      {
        path: "connect",
        loader: keepRequest,
        lazy: async () => ({ Component: (await import("./tokens/ConnectPage")).ConnectPage }),
      },
      {
        element: <SignedInLayout />,
        children: [
          { index: true, loader: () => redirect("/dashboards") },
          { path: "dashboards", element: <DashboardsPage /> },
          {
            path: "dashboards/:id/:mode?",
            lazy: async () => ({ Component: (await import("./dashboards/DashboardPage")).DashboardPage }),
          },
          { path: "questions", element: <QuestionsPage /> },
          {
            path: "questions/:id",
            handle: workspace,
            lazy: async () => ({ Component: (await import("./questions/QuestionPage")).QuestionPage }),
          },
          {
            path: "library",
            lazy: async () => ({ Component: (await import("./library/LibraryPage")).LibraryPage }),
          },
          {
            path: "alerts",
            lazy: async () => ({ Component: (await import("./alerts/AlertsPage")).AlertsPage }),
          },
          {
            path: "reports",
            lazy: async () => ({ Component: (await import("./reports/ReportsPage")).ReportsPage }),
          },
          {
            path: "events",
            lazy: async () => ({ Component: (await import("./events/EventsPage")).EventsPage }),
          },
          {
            path: "events/addresses",
            lazy: async () => ({ Component: (await import("./events/AddressesPage")).AddressesPage }),
          },
          {
            path: "lists",
            lazy: async () => ({ Component: (await import("./pasted/ListsPage")).ListsPage }),
          },
          { path: "connections", element: <ConnectionsPage /> },
          {
            path: "connections/new",
            lazy: async () => ({ Component: (await import("./connections/ConnectionPage")).NewConnectionPage }),
          },
          {
            path: "connections/:id/:section?",
            lazy: async () => ({ Component: (await import("./connections/ConnectionPage")).ConnectionPage }),
          },
          {
            path: "users",
            lazy: async () => ({ Component: (await import("./users/UsersPage")).UsersPage }),
          },
          // Where the settings for signing in were at first.
          { path: "users/sign-in", loader: () => redirect("/settings") },
          {
            path: "users/groups",
            lazy: async () => ({ Component: (await import("./users/UsersPage")).UsersPage }),
          },
          {
            path: "users/groups/:id",
            lazy: async () => ({ Component: (await import("./groups/PeopleGroupPage")).PeopleGroupPage }),
          },
          {
            path: "users/groups/provider/:id",
            lazy: async () => ({ Component: (await import("./groups/ProviderGroupPage")).ProviderGroupPage }),
          },
          {
            path: "users/:id/:section?",
            lazy: async () => ({ Component: (await import("./users/UserPage")).UserPage }),
          },
          {
            path: "activity/:section?",
            lazy: async () => ({ Component: (await import("./activity/ActivityPage")).ActivityPage }),
          },
          {
            path: "settings",
            lazy: async () => ({ Component: (await import("./settings/SettingsPage")).SettingsPage }),
          },
          {
            path: "import",
            lazy: async () => ({ Component: (await import("./importing/ImportPage")).ImportPage }),
          },
          {
            path: "account",
            lazy: async () => ({ Component: (await import("./account/AccountPage")).AccountPage }),
          },
          { path: "*", element: <NotFoundPage /> },
        ],
      },
    ],
  },
];
