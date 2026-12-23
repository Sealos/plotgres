interface ArchiveNoteProps {
  hasQuestion?: boolean;
  hasDashboard?: boolean;
}

/** What happens to something that is deleted, for the dialog that asks. */
export const ArchiveNote = ({ hasQuestion = false, hasDashboard = false }: ArchiveNoteProps) => (
  <p>
    You can restore it from the archive of the library.
    {hasQuestion && " Until then, the cards of a question say that it is in the archive, and its schedule and alerts stand still."}
    {hasDashboard && " Until then, the reports of a dashboard are not sent. Its public links stop at once, and work again when it is restored."}
  </p>
);
