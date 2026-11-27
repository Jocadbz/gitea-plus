"use strict";

(() => {
  const home = document.querySelector("[data-gp-home]");
  if (home) {
    fetch("/-/plus/api/v1/landing", { cache: "no-store" })
      .then((response) => {
        if (!response.ok) throw new Error("Landing unavailable");
        return response.json();
      })
      .then((data) => {
        const title = home.querySelector("[data-gp-home-title]");
        const intro = home.querySelector("[data-gp-home-intro]");
        const website = home.querySelector("[data-gp-home-website]");
        if (title && typeof data.title === "string") title.textContent = data.title;
        if (intro && typeof data.intro === "string") intro.textContent = data.intro;
        if (website && typeof data.website === "string") {
          const parsed = new URL(data.website);
          if (parsed.protocol === "https:") website.href = parsed.href;
        }
      })
      .catch(() => {});
  }
  const navbar = document.querySelector("#navbar .navbar-left");
  if (navbar && !navbar.querySelector(".gp-settings-link")) {
    fetch("/-/plus/api/v1/me", { cache: "no-store" })
      .then(async (response) => {
        if (response.status !== 200 && response.status !== 401) return;
        const link = document.createElement("a");
        link.className = "item gp-settings-link";
        link.href = "/-/plus/settings";
        link.textContent = "Plus settings";
        navbar.append(link);
        if (response.ok) {
          const me = await response.json();
          if (me.is_admin === true) {
            const admin = document.createElement("a");
            admin.className = "item gp-admin-link";
            admin.href = "/-/plus/admin";
            admin.textContent = "Plus admin";
            navbar.append(admin);
          }
        }
      })
      .catch(() => {});
  }
  // This marker was observed on the target's personal profile. If Gitea
  // changes its markup, do nothing rather than affecting another page.
  const profile = document.querySelector(".page-content.user.profile");
  const card = profile && profile.querySelector("#profile-avatar-card");
  const bio = profile && profile.querySelector("#readme_profile");
  const parts = location.pathname.split("/").filter(Boolean);
  if (!card || parts.length !== 1 || card.querySelector(".gp-account-age")) return;

  let login;
  try {
    login = decodeURIComponent(parts[0]);
  } catch {
    return;
  }
  if (!login || login.includes("/") || login.includes("\\")) return;
  if (bio && !profile.querySelector(".gp-biography-heading")) {
    const heading = document.createElement("h2");
    heading.className = "gp-root gp-biography-heading";
    heading.textContent = "Biography";
    bio.before(heading);
  }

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
        const container = profile.querySelector(".ui.container") || card.parentElement;
        container.prepend(banner);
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
      if (!data.languages || profile.querySelector(".gp-languages")) return;
      const section = document.createElement("section");
      section.className = "gp-root gp-languages";
      const heading = document.createElement("h2");
      heading.textContent = "Repository languages";
      section.append(heading);
      const summary = document.createElement("p");
      summary.textContent = "Composition of public, owned repositories" +
        (data.languages.status === "partial" ? " (partial coverage)." : ".");
      section.append(summary);
      if (data.coverage && data.languages.status === "partial") {
        const coverage = document.createElement("p");
        coverage.textContent = `${data.coverage.repositories_scanned} of ${data.coverage.repositories_expected} eligible repositories scanned.`;
        section.append(coverage);
      }
      if (data.languages.status === "unavailable") {
        const unavailable = document.createElement("p");
        unavailable.textContent = "Language data is unavailable.";
        section.append(unavailable);
      } else if (!Array.isArray(data.languages.items) || data.languages.items.length === 0) {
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
      (bio || card).after(section);

      if (data.calendar && Array.isArray(data.calendar.days)) {
        const activity = document.createElement("section");
        activity.className = "gp-root gp-activity";
        const title = document.createElement("h2");
        title.textContent = "Public commits in owned repositories";
        activity.append(title);
        const summary = document.createElement("p");
        summary.textContent = `${data.calendar.total} commits in the last 365 UTC days` +
          (data.calendar.status === "partial" ? " (partial history; counts may be incomplete)." : ".");
        activity.append(summary);
        if (data.coverage && data.coverage.unresolved_authors > 0) {
          const warning = document.createElement("p");
          warning.textContent = `${data.coverage.unresolved_authors} commits have unresolved authors and were not counted.`;
          activity.append(warning);
        }
        const grid = document.createElement("div");
        grid.className = "gp-calendar";
        grid.setAttribute("aria-label", summary.textContent);
        const first = new Date(data.calendar.days[0].date + "T00:00:00Z");
        const padding = (first.getUTCDay() + 6) % 7;
        for (let i = 0; i < padding; i++) {
          const blank = document.createElement("span");
          blank.className = "gp-day gp-padding";
          grid.append(blank);
        }
        for (const day of data.calendar.days) {
          const cell = document.createElement("span");
          const count = Number(day.count);
          const level = count >= 8 ? 4 : count >= 4 ? 3 : count >= 2 ? 2 : count >= 1 ? 1 : 0;
          cell.className = `gp-day gp-level-${level}`;
          cell.title = `${day.date}: ${count} commits`;
          cell.setAttribute("aria-label", cell.title);
          cell.tabIndex = 0;
          grid.append(cell);
        }
        activity.append(grid);
        if (data.weekly && Array.isArray(data.weekly.weeks)) {
          const svgNS = "http://www.w3.org/2000/svg";
          const chart = document.createElementNS(svgNS, "svg");
          const weeks = data.weekly.weeks;
          const max = Math.max(1, ...weeks.flatMap((week) => [Number(week.additions) || 0, Number(week.deletions) || 0]));
          chart.setAttribute("viewBox", `0 0 ${Math.max(1, weeks.length * 8)} 110`);
          chart.setAttribute("role", "img");
          chart.setAttribute("aria-label", "Weekly additions above and deletions below the baseline. Exact values are in the table.");
          chart.classList.add("gp-weekly-chart");
          const baseline = document.createElementNS(svgNS, "line");
          baseline.setAttribute("x1", "0");
          baseline.setAttribute("x2", String(weeks.length * 8));
          baseline.setAttribute("y1", "55");
          baseline.setAttribute("y2", "55");
          baseline.setAttribute("stroke", "#dedede");
          chart.append(baseline);
          weeks.forEach((week, index) => {
            for (const [kind, color] of [["additions", "#7dba95"], ["deletions", "#d18585"]]) {
              const value = Math.max(0, Number(week[kind]) || 0);
              const height = value / max * 50;
              const bar = document.createElementNS(svgNS, "rect");
              bar.setAttribute("x", String(index * 8));
              bar.setAttribute("y", String(kind === "additions" ? 55 - height : 55));
              bar.setAttribute("width", "6");
              bar.setAttribute("height", String(height));
              bar.setAttribute("fill", color);
              const tip = document.createElementNS(svgNS, "title");
              tip.textContent = `${week.start}: ${value} ${kind}`;
              bar.append(tip);
              chart.append(bar);
            }
          });
          activity.append(chart);
          const details = document.createElement("details");
          const label = document.createElement("summary");
          label.textContent = "Weekly additions and deletions" +
            (data.weekly.status === "partial" ? " (partial)" : "");
          details.append(label);
          const description = document.createElement("p");
          description.textContent = "Summed commit diff statistics, not current codebase size.";
          details.append(description);
          const table = document.createElement("table");
          const head = document.createElement("tr");
          for (const value of ["Week (UTC)", "Additions", "Deletions"]) {
            const cell = document.createElement("th");
            cell.scope = "col";
            cell.textContent = value;
            head.append(cell);
          }
          table.append(head);
          for (const week of data.weekly.weeks) {
            const row = document.createElement("tr");
            for (const value of [week.start, week.additions, week.deletions]) {
              const cell = document.createElement("td");
              cell.textContent = String(value);
              row.append(cell);
            }
            table.append(row);
          }
          details.append(table);
          activity.append(details);
        }
        section.after(activity);
      }
      if (Array.isArray(data.badges) && data.badges.length > 0) {
        const sectionBadges = document.createElement("section");
        sectionBadges.className = "gp-root gp-badges";
        const headingBadges = document.createElement("h2");
        headingBadges.textContent = "Achievements";
        sectionBadges.append(headingBadges);
        const list = document.createElement("ul");
        for (const badge of data.badges) {
          if (typeof badge.title !== "string" || typeof badge.description !== "string") continue;
          const row = document.createElement("li");
          row.textContent = badge.title;
          row.title = badge.description;
          row.setAttribute("aria-label", `${badge.title}: ${badge.description}`);
          list.append(row);
        }
        sectionBadges.append(list);
        (profile.querySelector(".gp-activity") || section).after(sectionBadges);
      }
    })
    .catch(() => {});
})();
