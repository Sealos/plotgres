import { useEffect, useMemo, useState } from "react";

import { type ApiError, isAborted } from "../api/errors";
import { describeError, toApiError } from "../api/failures";
import type { Parameter } from "../api/types";
import { useSession } from "../session/session";
import type { Choices, Compiled } from "./choices";
import type { Definition, SourceQuestion } from "./definition";

/** Typing goes on for a moment, and only its end is worth asking about. */
const pause = 250;

interface Question {
  path: string;
  /** JSON, so that the same question is asked only once. */
  body: string;
  /** Of the schema that the screen knows. After a newer one, the answer can be another. */
  loadedAt: string;
}

interface Answered<T> {
  about: Question;
  data?: T | undefined;
  /** What the data is about. It can be older than an error. */
  answeredBody?: string | undefined;
  error?: ApiError;
}

interface Asked<T> {
  data: T | undefined;
  /** What `data` is about, as JSON. */
  body: string | undefined;
  /** Whether the answer is about what is on the screen now. */
  isCurrent: boolean;
  error: ApiError | undefined;
  retry: () => void;
}

const isSame = (a: Question, b: Question) => a.path === b.path && a.body === b.body && a.loadedAt === b.loadedAt;

/**
 * Asks about what is on the screen again whenever that changes. The last answer stays until
 * the next one is there, unless it is about another connection.
 */
function useAsked<T>(question: Question | undefined, wait: number): Asked<T> {
  const { api, renewals } = useSession();
  const [answered, setAnswered] = useState<Answered<T>>();
  const [attempt, setAttempt] = useState(0);
  const { path, body, loadedAt } = question ?? {};
  useEffect(() => {
    if (path === undefined || body === undefined || loadedAt === undefined) {
      return;
    }
    const about = { path, body, loadedAt };
    const controller = new AbortController();
    const { signal } = controller;
    const timer = window.setTimeout(() => {
      api.request<T>(path, { method: "POST", body: JSON.parse(body) as unknown, signal }).then(
        (data) => {
          if (!signal.aborted) {
            setAnswered({ about, data, answeredBody: body });
          }
        },
        (error: unknown) => {
          if (!isAborted(error, signal)) {
            setAnswered((before) => ({
              ...(before?.about.path === path ? { data: before.data, answeredBody: before.answeredBody } : {}),
              about,
              error: toApiError(error),
            }));
          }
        },
      );
    }, wait);
    return () => {
      window.clearTimeout(timer);
      controller.abort();
    };
  }, [api, renewals, attempt, path, body, loadedAt, wait]);
  const isCurrent = answered !== undefined && question !== undefined && isSame(answered.about, question);
  return {
    data: answered?.about.path === path ? answered?.data : undefined,
    body: answered?.answeredBody,
    isCurrent: isCurrent && answered.error === undefined,
    error: isCurrent ? answered.error : undefined,
    retry: () => {
      setAttempt((count) => count + 1);
    },
  };
}

function questionFor(
  connectionId: string | undefined,
  what: "compile" | "choices",
  body: object | undefined,
  loadedAt: string | undefined,
) {
  return connectionId === undefined || body === undefined || loadedAt === undefined
    ? undefined
    : { path: `/api/connections/${connectionId}/builder/${what}`, body: JSON.stringify(body), loadedAt };
}

/** Which saved questions a definition belongs to. */
const from = (questionId: string | undefined, startsFrom: string | undefined) => ({
  ...(questionId === undefined ? {} : { question_id: questionId }),
  ...(startsFrom === undefined ? {} : { starts_from: startsFrom }),
});

/** Whether the parts of two definitions have the same places, so that a notice about one is at the right place in the other. */
const haveSamePlaces = (a: Definition, b: Definition) =>
  (["joins", "formulas", "columns", "filters", "sorts"] as const).every((name) => a[name].length === b[name].length);

/** The SQL of a definition, or what is wrong with it. */
export function useCompiled(
  connectionId: string | undefined,
  definition: Definition | undefined,
  parameters: readonly Parameter[],
  loadedAt: string | undefined,
  /** The saved question that it is a change of. It cannot read itself. */
  questionId?: string,
  /** The saved question from whose answer somebody went on. */
  startsFrom?: string,
) {
  const asked = useAsked<Compiled>(
    questionFor(
      connectionId,
      "compile",
      definition && { definition, parameters, ...from(questionId, startsFrom) },
      loadedAt,
    ),
    pause,
  );
  const { body } = asked;
  const about = useMemo(
    () => (body === undefined ? undefined : (JSON.parse(body) as { definition: Definition }).definition),
    [body],
  );
  return {
    ...asked,
    /** Whether its notices can stay on the screen until there are new ones, so that nothing jumps while typing. */
    fits: asked.isCurrent || (about !== undefined && definition !== undefined && haveSamePlaces(about, definition)),
  };
}

/** What can be added to a definition, which depends only on its tables. */
export function useChoices(
  connectionId: string | undefined,
  definition: Definition | undefined,
  loadedAt: string | undefined,
  questionId?: string,
  startsFrom?: string,
) {
  const tables = useMemo(
    () => definition && { source: definition.source, joins: definition.joins, columns: [] },
    [definition],
  );
  return useAsked<Choices>(
    questionFor(connectionId, "choices", tables && { definition: tables, ...from(questionId, startsFrom) }, loadedAt),
    0,
  );
}

/** Asks for the columns of a question before another one reads it. It says why if that is not possible. */
export function useSourceQuestion(connectionId: string, questionId: string | undefined) {
  const { api } = useSession();
  const ask = <T>(what: "choices" | "compile", id: string) =>
    api.request<T>(`/api/connections/${connectionId}/builder/${what}`, {
      method: "POST",
      body: {
        definition: { source: { alias: "source", question_id: id }, columns: [{ aggregate: "count" }] },
        ...(questionId === undefined ? {} : { question_id: questionId }),
      },
    });
  return async (id: string): Promise<SourceQuestion | string> => {
    try {
      const [{ source }, { problems }] = await Promise.all([ask<Choices>("choices", id), ask<Compiled>("compile", id)]);
      return problems[0]?.message ?? source ?? "The question cannot be read.";
    } catch (error) {
      return describeError(toApiError(error));
    }
  };
}
