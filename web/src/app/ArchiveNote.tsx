/** What happens to what is deleted, for the dialog that asks. */
export const ArchiveNote = ({ questions, dashboards }: { questions: number; dashboards: number }) => (
  <p>
    You can restore {questions + dashboards === 1 ? "it" : "them"} from the archive of the library.
    {questions === 1 && " Until then, the cards of the question say that it is in the archive, and its schedule and alerts stand still."}
    {questions > 1 && " Until then, the cards of the questions say that they are in the archive, and their schedules and alerts stand still."}
  </p>
);
