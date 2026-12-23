import type { ApiClient } from "../api/client";
import type { Question } from "../api/types";
import { toDraft, toQuestionInput } from "../questions/draft";

/** Saves a question once more, in the same folder. The copy is not on dashboards, and has no schedule and no alerts. */
export async function duplicate(api: ApiClient, id: string): Promise<Question> {
  const original = await api.request<Question>(`/api/questions/${id}`);
  const copy = { ...toDraft(original), version: undefined, folderId: original.folder_id };
  // A name that is as long as allowed has no room for more.
  copy.name = `${copy.name.slice(0, 190)} (copy)`;
  return api.request<Question>("/api/questions", { method: "POST", body: toQuestionInput(copy, original.visualization) });
}
