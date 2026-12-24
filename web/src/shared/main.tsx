import { StrictMode } from "react";
import { createRoot } from "react-dom/client";

import "../styles/tokens.css";
import "../styles/base.css";
import { SharedPage } from "./SharedPage";

const root = document.getElementById("root");
if (root === null) {
  throw new Error("shared.html has no #root element");
}

createRoot(root).render(
  <StrictMode>
    <SharedPage embedded={window.location.pathname !== "/shared"} signed={window.location.pathname === "/embed/signed"} />
  </StrictMode>,
);
