/** What a change does besides, before somebody confirms it. The sentences are those of the server, for a restore and an import. */
export function Effects({ outside, ends }: { outside: readonly string[]; ends: readonly string[] }) {
  return (
    <>
      {outside.map((what, index) => (
        <p key={index}>{what}</p>
      ))}
      <Sentences title="This goes or stops:" all={ends} />
    </>
  );
}

export function Sentences({ title, all }: { title: string; all: readonly string[] }) {
  return all.length === 0 ? null : (
    <>
      <p>{title}</p>
      <ul>
        {all.map((what, index) => (
          <li key={index}>{what}</li>
        ))}
      </ul>
    </>
  );
}
