import { Skeleton } from "../ui";
import styles from "./QuestionWorkspace.module.css";
import { usePaneSizes } from "./usePaneSizes";

/** The parts of a question at their places, so that nothing jumps when it arrives. */
export function WorkspaceSkeleton() {
  const [sizes] = usePaneSizes();
  return (
    <div aria-hidden="true" className={styles.workspace}>
      <div className={styles.toolbar} />
      <div className={styles.panes}>
        {sizes.browserOpen && (
          <div className={styles.outlinedPane} style={{ width: sizes.browser }}>
            <Skeleton shape="rows" />
          </div>
        )}
        <div className={styles.main}>
          <div className={styles.outlinedEditor} style={{ height: `${String(sizes.editor)}%` }}>
            <Skeleton shape="rows" />
          </div>
          <div className={styles.result}><Skeleton shape="bars" /></div>
        </div>
      </div>
    </div>
  );
}
