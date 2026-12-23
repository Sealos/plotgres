import type { Question, QuestionSummary } from "../api/types";
import { useResource } from "../api/useResource";
import { visualizationIcons, visualizationNames } from "../app/library";
import { LinkButton } from "../app/LinkButton";
import { ResourceView } from "../app/ResourceView";
import { TimeAgo } from "../app/TimeAgo";
import { fromSent } from "../builder/definition";
import { stepsOf } from "../builder/words";
import { labelOf } from "../sql/parameters";
import { tokenize } from "../sql/tokens";
import { keywords, statementKeywords } from "../sql/vocabulary";
import { Icon } from "../ui";
import { toDeclaration } from "./draft";
import styles from "./QuestionPreview.module.css";

/** What a question is and how it is asked, without running it. */
export function QuestionPreview({ question }: { question: QuestionSummary }) {
  const { id, name, description, visualization_type: type, connection, created_by: author, updated_at: changed, updated_by: editor } = question;
  // The list has no definitions. The server leaves out what this person may not see.
  const whole = useResource<Question>(`/api/questions/${encodeURIComponent(id)}`);
  return (
    <article aria-label={name} className={styles.preview}>
      <header>
        <p className={styles.type}><Icon name={visualizationIcons[type]} />{visualizationNames[type]}</p>
        <LinkButton to={`/questions/${id}`} icon="expand">Open question</LinkButton>
      </header>
      <h2>{name}</h2>
      {description !== "" && <p className={styles.description}>{description}</p>}
      <dl>
        <dt>Connection</dt>
        <dd>{connection.name}</dd>
        <dt>Author</dt>
        <dd>{author.name}</dd>
        <dt>Last change</dt>
        <dd><TimeAgo time={changed} />{editor != null && ` by ${editor.name}`}</dd>
      </dl>
      <ResourceView resource={whole} loading="Loading the question" failed="The question could not be loaded">
        {({ sql, definition, parameters }) => (
          <>
            {parameters.length > 0 && (
              <section>
                <h3>Asks for</h3>
                <p>{parameters.map((parameter) => labelOf(toDeclaration(parameter))).join(", ")}</p>
              </section>
            )}
            {definition !== undefined ? (
              <section>
                <h3>Steps</h3>
                <dl>
                  {stepsOf(fromSent(definition)).map(({ step, does }, index) => (
                    <div key={index}>
                      <dt>{step}</dt>
                      <dd>{does}</dd>
                    </div>
                  ))}
                </dl>
              </section>
            ) : sql !== undefined && (
              <section>
                <h3>SQL</h3>
                <Sql text={sql} />
              </section>
            )}
          </>
        )}
      </ResourceView>
    </article>
  );
}

const vocabulary = new Set([...keywords, ...statementKeywords].flatMap((phrase) => phrase.split(" ")));
/** Longer ones are shown without colours. */
const longestColored = 30_000;

/** SQL to read, with the colours of the editor but without loading it. */
function Sql({ text }: { text: string }) {
  const tokens = text.length > longestColored ? [] : tokenize(text);
  const parts: { kind: string | undefined; text: string }[] = [];
  let end = 0;
  for (const { kind, from, to } of tokens) {
    const word = text.slice(from, to);
    parts.push({ kind: undefined, text: text.slice(end, from) }, { kind: kind === "word" && vocabulary.has(word.toLowerCase()) ? "keyword" : kind, text: word });
    end = to;
  }
  parts.push({ kind: undefined, text: text.slice(end) });
  return (
    <pre tabIndex={0} aria-label="SQL" className={styles.sql}>
      {parts.map((part, index) => (part.kind === undefined ? part.text : <span key={index} data-kind={part.kind}>{part.text}</span>))}
    </pre>
  );
}
