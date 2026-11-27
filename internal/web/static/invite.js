"use strict";
(() => {
  const code = location.hash.slice(1);
  if (!code) return;
  history.replaceState(null, "", location.pathname);
  const input = document.getElementById("token");
  if (input && /^[A-Za-z0-9_-]{43}$/.test(code)) input.value = code;
})();
