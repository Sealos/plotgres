import { use } from "react";
import { createPortal } from "react-dom";

import { useFrame } from "../shell/frame";
import { Skeleton, useWide } from "../ui";
import { WorkspaceListContext } from "./listContext";
import styles from "./QuestionWorkspace.module.css";
import { usePaneSizes } from "./usePaneSizes";

/** The parts of a question at their places, so that nothing jumps when it arrives. */
export function WorkspaceSkeleton() {
  const [sizes] = usePaneSizes();
  const frame = useFrame();
  const wide = useWide();
  const list = use(WorkspaceListContext);
  const pane = sizes.browserOpen && (
    <div className={styles.outlinedPane} style={{ width: sizes.browser }}>
      {sizes.pane === "list" && list !== undefined ? (
        <div className={styles.outlinedList}>{list}</div>
      ) : (
        <Skeleton shape="rows" />
      )}
    </div>
  );
  return (
    <div aria-hidden="true" className={styles.workspace}>
      <div className={styles.panes}>
        {wide && frame !== undefined
          ? frame.side !== null &&
            createPortal(
              <div aria-hidden="true" inert className={styles.column}>
                {pane}
              </div>,
              frame.side,
            )
          : pane}
        <div className={styles.main}>
          <div className={styles.outlinedEditor} style={{ height: `${String(sizes.editor)}%` }}>
            <Skeleton shape="rows" />
          </div>
          <div className={styles.result}>
            <Skeleton shape="bars" />
          </div>
        </div>
      </div>
    </div>
  );
}
