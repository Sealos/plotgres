import type { ApiClient } from "../api/client";
import type { DashboardFilter, Parameter } from "../api/types";
import type { FoundChoices, LoadList } from "../sql/choices";

const ask = (api: ApiClient, path: string, body: object, signal: AbortSignal) =>
  api.request<FoundChoices>(path, { method: "POST", body, signal });

/** The lists of the parameters of a saved question. */
export const listsOfQuestion =
  (api: ApiClient, id: string): LoadList =>
  (name, search, signal) =>
    ask(api, `/api/questions/${id}/parameters/${encodeURIComponent(name)}/choices`, search, signal);

/** The lists of the filters of a saved dashboard. */
export const listsOfDashboard =
  (api: ApiClient, id: string, filters: readonly DashboardFilter[]): LoadList =>
  (name, { values, ...search }, signal) =>
    ask(
      api,
      `/api/dashboards/${id}/filters/${filters.find((filter) => filter.name === name)?.id ?? ""}/choices`,
      { ...search, filters: values },
      signal,
    );

/** The lists of a question that is being written or built. */
export const listsOfDraft =
  (api: ApiClient, connectionId: string, parameters: readonly Parameter[]): LoadList =>
  (name, search, signal) =>
    ask(
      api,
      "/api/choices",
      {
        ...search,
        parameter: name,
        parameters: parameters.map((parameter) =>
          // Those of the others can be incomplete still.
          ({
            ...parameter,
            choices:
              parameter.name !== name || parameter.choices === undefined
                ? undefined
                : parameter.choices.from === "column"
                  ? { ...parameter.choices, connection_id: connectionId }
                  : parameter.choices,
          }),
        ),
      },
      signal,
    );
