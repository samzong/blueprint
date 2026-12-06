import { useState } from "react";
import { createRoot } from "react-dom/client";

function App() {
  const [count, setCount] = useState(0);
  return <main className="max-w-3xl mx-auto p-8">
    <p className="text-bp-muted">{"__PROJECT_NAME__"}</p>
    <h1 className="text-4xl font-semibold tracking-tight">{"__PROJECT_TITLE__"}</h1>
    <p className="text-bp-muted leading-relaxed">Turn an idea into something you can try.</p>
    <button className="bg-bp-accent text-white px-4 py-2 rounded-lg" onClick={() => setCount(count + 1)}>Count: {count}</button>
    <p role="status">{count === 0 ? "Try the button." : `You clicked ${count} times.`}</p>
  </main>;
}

createRoot(document.getElementById("root")!).render(<App />);
