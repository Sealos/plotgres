import { type DragEvent, useState } from "react";

import { droppedItems, mayDrop, useDrop } from "./moving";

/** Makes a folder take questions and dashboards. Spread the result on its element, and mark it while `data-over` is there. */
export function useDropTarget(folderId: string, enabled = true) {
  const drop = useDrop();
  const [over, setOver] = useState(false);
  return !enabled ? {} : {
    "data-over": over || undefined,
    onDragOver: (event: DragEvent) => {
      if (mayDrop(event.dataTransfer)) {
        event.preventDefault();
        event.dataTransfer.dropEffect = "move";
        setOver(true);
      }
    },
    onDragLeave: () => { setOver(false); },
    onDrop: (event: DragEvent) => {
      event.preventDefault();
      setOver(false);
      drop(folderId, droppedItems(event.dataTransfer));
    },
  };
}
