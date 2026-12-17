---
invariants: |
  {"requiredSelectors":["main", "h1"]}
---

# Technical report

Use this Theme for a report that people read on screen or print on A4 paper.
Set the HTML language to the language of the text.
Start with the decision, its conditions and the limit that matters most.

Write the report in one `main` element. Use an `h1` for the title and an `h2` for each section.
Use `.lead` for the main result, `.note` for measurement details and `aside.caution` for risks.
Give each figure a caption with units and a description of the sample.
Use `thead` for column labels and `.num` for numeric cells.
Wrap wide tables in a focusable `.table-wrap` with an accessible name.

```html
<main>
  <p class="eyebrow">Capacity study</p>
  <h1>Peak demand</h1>
  <p class="lead">State the result and the load that produced it.</p>
  <section>
    <h2>Response times</h2>
    <figure>
      <img src="assets/chart.svg" alt="Response time by hour">
      <figcaption>Explain the sample and the unit of time.</figcaption>
    </figure>
  </section>
</main>
```

## Print layout

Chromium sets page breaks, repeats table headers and numbers physical pages.
A section can span several pages. Keep the content in reading order.
For a chapter that must start on a new page, use `<section class="sheet">`.
Avoid fixed heights, manual page numbers and one wrapper per physical page.

Set short running labels in `assets/custom.css` if the report needs them.

```css
:root {
  --report-title: "Capacity study";
  --report-date: "January";
  --report-footer: "Peak demand";
}
```

Use `blueprint export report --format pdf` to inspect page breaks.
The screen view adapts to the window width.
Keep each figure and caption shorter than the printable area.
