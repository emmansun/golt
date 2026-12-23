(function () {
  "use strict";

  const vscode = typeof acquireVsCodeApi === "function" ? acquireVsCodeApi() : null;
  if (!vscode) {
    return;
  }

  const adoptButton = document.getElementById("adopt-button");
  const confirmButton = document.getElementById("confirm-adopt-button");
  const cancelButton = document.getElementById("cancel-preview-button");
  const openButton = document.getElementById("open-source");

  if (adoptButton && adoptButton.dataset.adoptAllowed === "true" && !adoptButton.disabled) {
    adoptButton.addEventListener("click", function () {
      adoptButton.disabled = true;
      vscode.postMessage({ type: "adopt" });
    });
  }

  if (confirmButton && confirmButton.dataset.adoptAllowed === "true" && !confirmButton.disabled) {
    confirmButton.addEventListener("click", function () {
      confirmButton.disabled = true;
      vscode.postMessage({ type: "confirm-adopt" });
    });
  }

  if (cancelButton) {
    cancelButton.addEventListener("click", function () {
      cancelButton.disabled = true;
      vscode.postMessage({ type: "cancel-preview" });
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
    if (message.type === "enable-adopt") {
      if (adoptButton && adoptButton.dataset.adoptAllowed === "true") {
        adoptButton.disabled = false;
      }
      if (confirmButton && confirmButton.dataset.adoptAllowed === "true") {
        confirmButton.disabled = false;
      }
      if (cancelButton) {
        cancelButton.disabled = false;
      }
    }
  });
})();
