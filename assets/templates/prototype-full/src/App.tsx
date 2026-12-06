import { useState } from "react";
import { content } from "./data/content";

export default function App() {
  const [selected, setSelected] = useState(0);
  return <main className="max-w-3xl mx-auto p-8">
    <header><p className="text-bp-muted">{content.name}</p><h1 className="text-4xl font-semibold tracking-tight">{content.title}</h1></header>
    <p className="text-bp-muted">A small workspace for your next idea.</p>
    <nav aria-label="Steps" className="flex flex-wrap gap-2">
      {content.items.map((item, index) => <button key={item} aria-pressed={selected === index} onClick={() => setSelected(index)}>{index + 1}. {item}</button>)}
    </nav>
    <section className="mt-8" aria-live="polite"><h2 className="text-2xl">{content.items[selected]}</h2><p>Edit the source files to build your own workflow.</p></section>
  </main>;
}
