(function () {
  "use strict";

  const vscode = typeof acquireVsCodeApi === "function" ? acquireVsCodeApi() : null;
  if (!vscode) {
    return;
  }

  const adoptButton = document.getElementById("adopt-button");
  const openButton = document.getElementById("open-source");

  if (adoptButton && adoptButton.dataset.adoptAllowed === "true" && !adoptButton.disabled) {
    adoptButton.addEventListener("click", function () {
      adoptButton.disabled = true;
      vscode.postMessage({ type: "adopt" });
    });
  }

  if (openButton) {
    openButton.addEventListener("click", function () {
      vscode.postMessage({ type: "open-source" });
    });
  }

  window.addEventListener("message", function (event) {
    const message = event.data;
    if (!message || typeof message !== "object") {
      return;
    }
    if (message.type === "enable-adopt" && adoptButton && adoptButton.dataset.adoptAllowed === "true") {
      adoptButton.disabled = false;
    }
  });
})();
