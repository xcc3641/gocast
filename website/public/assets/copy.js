// Copy buttons next to the install commands. Without this script the
// buttons stay hidden and the commands can still be selected by hand.
for (const button of document.querySelectorAll(".copy-btn")) {
  const code = button.parentElement.querySelector("code");
  if (!code || !navigator.clipboard) continue;
  const label = button.textContent;
  button.hidden = false;
  button.addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(code.textContent);
      button.textContent = button.dataset.copied;
      setTimeout(() => { button.textContent = label; }, 1500);
    } catch {}
  });
}
