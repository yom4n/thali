// Runs before the first paint, so that the page never flashes in the wrong colours.
(() => {
  const dark = matchMedia("(prefers-color-scheme: dark)");
  window.setLook = () => {
    let mode = "system";
    try { mode = localStorage.getItem("mode") || mode; } catch { /* private window */ }
    const d = mode === "system" ? dark.matches : mode === "dark";
    document.documentElement.dataset.mode = d ? "dark" : "light";
    document.querySelector("meta[name=theme-color]")?.setAttribute("content", d ? "#13181d" : "#eceff2");
  };
  dark.addEventListener("change", window.setLook);
  window.setLook();
})();
