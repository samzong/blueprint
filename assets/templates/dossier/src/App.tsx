import { useState } from "react";
import { content } from "./data/content";

export default function App() {
  const [section, setSection] = useState(0);
  return <main className="max-w-5xl mx-auto p-8">
    <header><p className="text-bp-muted">{content.name} / Research notes</p><h1 className="text-4xl font-semibold tracking-tight">{content.title}</h1><p className="text-bp-muted">A working brief. Replace the sample findings with your research.</p></header>
    <nav aria-label="Sections" className="flex gap-2 my-8">{content.sections.map((label, index) => <button key={label} aria-pressed={section === index} onClick={() => setSection(index)}>{label}</button>)}</nav>
    <section aria-live="polite" aria-label={content.sections[section]}>
      {section === 0 ? <><div className="grid grid-cols-1 md:grid-cols-3 gap-4">{content.metrics.map(metric => <article className="p-4 border rounded-lg" key={metric.label}><p className="text-bp-muted">{metric.label}</p><strong className="text-2xl">{metric.value}</strong></article>)}</div><h2 className="text-2xl mt-8">Working conclusion</h2><p>Start with the decision, then show the evidence and its limits.</p></> : <div className="evidence"><table><caption>Sample evidence</caption><thead><tr><th scope="col">Source</th><th scope="col">Finding</th><th scope="col">Confidence</th></tr></thead><tbody>{content.evidence.map(row => <tr key={row.source}><th scope="row">{row.source}</th><td>{row.finding}</td><td>{row.confidence}</td></tr>)}</tbody></table></div>}
    </section>
  </main>;
}
