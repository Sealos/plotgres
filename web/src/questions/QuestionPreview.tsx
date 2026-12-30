import type { Question, QuestionSummary } from "../api/types";
import { useResource } from "../api/useResource";
import { LastChange } from "../app/LastChange";
import { visualizationIcons, visualizationNames } from "../app/library";
import { LinkButton } from "../app/LinkButton";
import { ResourceView } from "../app/ResourceView";
import { fromSent } from "../builder/definition";
import { stepsOf } from "../builder/words";
import { SqlText } from "../editor/SqlText";
import { labelOf } from "../sql/parameters";
import { Icon } from "../ui";
import { toDeclaration } from "./declaration";
import styles from "./QuestionPreview.module.css";

/** What a question is and how it is asked, without running it. */
export function QuestionPreview({ question }: { question: QuestionSummary }) {
  const { id, name, description, visualization_type: type, connection, created_by: author } = question;
  // The list has no definitions. The server leaves out what this person may not see.
  const whole = useResource<Question>(`/api/questions/${encodeURIComponent(id)}`);
  return (
    <article aria-label={name} className={styles.preview}>
      <header>
        <p className={styles.type}>
          <Icon name={visualizationIcons[type]} />
          {visualizationNames[type]}
        </p>
        <LinkButton to={`/questions/${id}`} icon="expand">
          Open question
        </LinkButton>
      </header>
      <h2>{name}</h2>
      {description !== "" && <p className={styles.description}>{description}</p>}
      <dl>
        <dt>Connection</dt>
        <dd>{connection.name}</dd>
        <dt>Author</dt>
        <dd>{author.name}</dd>
        <dt>Last change</dt>
        <dd>
          <LastChange item={question} />
        </dd>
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
            ) : (
              sql !== undefined && (
                <section>
                  <h3>SQL</h3>
                  <pre tabIndex={0} aria-label="SQL" className={styles.sql}>
                    <SqlText text={sql} />
                  </pre>
                </section>
              )
            )}
          </>
        )}
      </ResourceView>
    </article>
  );
}
