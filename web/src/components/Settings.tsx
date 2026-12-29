import { settingsTab } from "../accounts";
import { AccountsTab } from "./Accounts";
import { AiTab } from "./AiSettings";
import { Modal } from "./Modal";

export function Settings() {
  const t = settingsTab.value;
  if (!t) return null;
  return (
    <Modal title={t === "ai" ? "AI settings" : "Account settings"} class="settings" onClose={() => (settingsTab.value = "")}>
      <div class="seg" role="group" aria-label="Settings sections">
        <button class="btn sm" aria-pressed={t === "accounts"} onClick={() => (settingsTab.value = "accounts")}>
          Accounts
        </button>
        <button class="btn sm" aria-pressed={t === "ai"} onClick={() => (settingsTab.value = "ai")}>
          AI
        </button>
      </div>
      <div class="aimbody setbody">{t === "ai" ? <AiTab /> : <AccountsTab />}</div>
    </Modal>
  );
}
