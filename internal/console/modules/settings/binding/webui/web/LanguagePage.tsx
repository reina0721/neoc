import { useEffect, useState } from "react";
import { PageHeader, PageSection, RadioGroup } from "@webui/sdk/ui";
import { useWebUITranslation } from "@webui/sdk/i18n";
import { selfPreferences, updateSelfPreferences } from "./api";
import { projectLanguageStorageKey } from "./identity.gen";
import styles from "./settings.module.css";

// 服务端保存跨设备语言偏好，宿主根据本地偏好解析当前设备的界面语言。
const languageOptions: Array<{ value: string; label: string }> = [
  { value: "zh-CN", label: "webui.settings.language.zhCN" },
  { value: "en-US", label: "webui.settings.language.enUS" },
];

export default function LanguagePage() {
  const { t } = useWebUITranslation("webui.settings");
  // 本地偏好缺失时先使用浏览器语言，直到读取到服务端偏好。
  const [current, setCurrent] = useState(() => localStorage.getItem(projectLanguageStorageKey) ?? (typeof navigator !== "undefined" && navigator.language.toLowerCase().startsWith("en") ? "en-US" : "zh-CN"));
  const [syncState, setSyncState] = useState<"loading" | "synced" | "offline">("loading");
  useEffect(() => {
    let cancelled = false;
    selfPreferences().then((server) => {
      if (cancelled) return;
      if (!localStorage.getItem(projectLanguageStorageKey)) {
        setCurrent(server.language);
      }
      setSyncState("synced");
    }).catch(() => { if (!cancelled) setSyncState("offline"); });
    return () => { cancelled = true; };
  }, []);
  const choose = (value: string) => {
    setCurrent(value);
    localStorage.setItem(projectLanguageStorageKey, value);
    updateSelfPreferences({ language: value }).catch(() => setSyncState("offline"));
    window.location.reload();
  };
  return <div className={`${styles.settingsModule} module-page`}>
    <PageHeader eyebrow={t("webui.settings.brand")} title={t("webui.settings.language.title")} description={t("webui.settings.language.description")} />
    {syncState === "offline" && <p className="page-meta" role="status">{t("webui.settings.language.syncOffline")}</p>}
    <div className="page-sections">
      <PageSection kicker={t("webui.settings.language.kicker")} title={t("webui.settings.language.interfaceTitle")}>
        <RadioGroup label={t("webui.settings.language.interfaceTitle")} value={current} options={languageOptions.map((option) => ({ value: option.value, label: t(option.label) }))} onValueChange={choose} className="setting-options" />
        <p className="page-meta">{t("webui.settings.language.reloadNote")}</p>
      </PageSection>
    </div>
  </div>;
}
