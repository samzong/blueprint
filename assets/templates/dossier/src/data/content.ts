export const content = {
  name: "__PROJECT_NAME__",
  title: "__PROJECT_TITLE__",
  sections: ["Overview", "Evidence"],
  metrics: [{ label: "Sources reviewed", value: "3" }, { label: "Open questions", value: "2" }, { label: "Next review", value: "Friday" }],
  evidence: [
    { source: "Interview notes", finding: "Readers need a clear next step.", confidence: "Medium" },
    { source: "Usage sample", finding: "Most visits start on the overview.", confidence: "Low" },
    { source: "Design review", finding: "Keep supporting evidence close to each claim.", confidence: "Medium" },
  ],
};
