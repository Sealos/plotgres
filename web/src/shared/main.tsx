import { StrictMode } from "react";
import { createRoot } from "react-dom/client";

import "../styles/tokens.css";
import "../styles/base.css";
import { withoutPath } from "../address";
import { SharedPage } from "./SharedPage";

const root = document.getElementById("root");
if (root === null) {
  throw new Error("shared.html has no #root element");
}

const page = withoutPath(window.location.pathname);
createRoot(root).render(
  <StrictMode>
    <SharedPage embedded={page !== "/shared"} signed={page === "/embed/signed"} />
  </StrictMode>,
);
