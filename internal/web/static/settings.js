"use strict";

(() => {
  const form = document.getElementById("gp-settings");
  const status = document.getElementById("gp-settings-status");
  if (!form || !status) return;

  form.addEventListener("submit", async (event) => {
    event.preventDefault();
    status.textContent = "Saving…";
    try {
      const accent = form.elements.accent.value.trim();
      const response = await fetch("/-/plus/api/v1/me/settings", {
        method: "PATCH",
        headers: { "Content-Type": "application/json", "X-CSRF-Token": form.elements.csrf.value },
        body: JSON.stringify({
          accent: accent || null,
          stats_visible: form.elements.stats_visible.checked,
          badges_visible: form.elements.badges_visible.checked,
          version: Number(form.elements.version.value),
        }),
      });
      if (!response.ok) throw new Error(response.status === 409 ? "Settings changed elsewhere; reload and try again." : "Could not save settings.");
      const saved = await response.json();
      form.elements.version.value = String(saved.version);
      status.textContent = "Settings saved.";
    } catch (error) {
      status.textContent = error.message || "Could not save settings.";
    }
  });
})();
