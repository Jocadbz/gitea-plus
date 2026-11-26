"use strict";

(() => {
  // This marker was observed on the target's personal profile. If Gitea
  // changes its markup, do nothing rather than affecting another page.
  const profile = document.querySelector(".page-content.user.profile");
  const card = profile && profile.querySelector("#profile-avatar-card");
  const parts = location.pathname.split("/").filter(Boolean);
  if (!card || parts.length !== 1 || card.querySelector(".gp-account-age")) return;

  let login;
  try {
    login = decodeURIComponent(parts[0]);
  } catch {
    return;
  }
  if (!login || login.includes("/") || login.includes("\\")) return;

  fetch("/-/plus/api/v1/profiles/" + encodeURIComponent(login), { cache: "no-store" })
    .then((response) => {
      if (!response.ok) throw new Error("Profile unavailable");
      return response.json();
    })
    .then((data) => {
      if (data.banner && typeof data.banner.url === "string" &&
          data.banner.url.startsWith("/-/plus/api/v1/profiles/") && !profile.querySelector(".gp-banner")) {
        const banner = document.createElement("img");
        banner.className = "gp-banner";
        banner.src = data.banner.url;
        banner.alt = data.banner.alt || "";
        card.before(banner);
      }
      if (!data.user || !data.user.created_at || card.querySelector(".gp-account-age")) return;
      const joined = new Date(data.user.created_at);
      const current = new Date();
      if (!Number.isFinite(joined.getTime()) || joined > current) return;
      const days = Math.floor((Date.UTC(current.getUTCFullYear(), current.getUTCMonth(), current.getUTCDate()) -
        Date.UTC(joined.getUTCFullYear(), joined.getUTCMonth(), joined.getUTCDate())) / 86400000);
      const element = document.createElement("div");
      element.className = "gp-root gp-account-age";
      if (typeof data.accent === "string" && /^#[0-9a-fA-F]{6}$/.test(data.accent)) {
        element.style.borderLeft = "3px solid " + data.accent;
      }
      const date = document.createElement("time");
      date.dateTime = joined.toISOString();
      date.textContent = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeZone: "UTC" }).format(joined);
      element.append("Joined ", date, ` · ${days} ${days === 1 ? "day" : "days"} here`);
      card.append(element);
    })
    .catch(() => {
      // The native Gitea profile remains unchanged if Plus is unavailable.
    });

  fetch("/-/plus/api/v1/profiles/" + encodeURIComponent(login) + "/stats", { cache: "no-store" })
    .then((response) => {
      if (!response.ok) throw new Error("Statistics unavailable");
      return response.json();
    })
    .then((data) => {
      if (!data.languages || data.languages.status !== "ready" ||
          !Array.isArray(data.languages.items) || card.parentElement.querySelector(".gp-languages")) return;
      const section = document.createElement("section");
      section.className = "gp-root gp-languages";
      const heading = document.createElement("h2");
      heading.textContent = "Repository languages";
      section.append(heading);
      const summary = document.createElement("p");
      summary.textContent = "Composition of public, owned repositories.";
      section.append(summary);
      if (data.languages.items.length === 0) {
        const empty = document.createElement("p");
        empty.textContent = "No language data available.";
        section.append(empty);
      } else {
        const list = document.createElement("ul");
        for (const item of data.languages.items) {
          if (typeof item.name !== "string" || typeof item.percent !== "number") continue;
          const row = document.createElement("li");
          row.textContent = `${item.name}: ${item.percent}%`;
          list.append(row);
        }
        section.append(list);
      }
      card.after(section);
    })
    .catch(() => {});
})();
