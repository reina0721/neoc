// Settings 只维护页面特有的模拟响应。共用接口由宿主与 IAM 的 mock 提供。
import type { WebUIMockRoute } from "@webui/sdk/mock";
import { projectMFAIssuer } from "./identity.gen";

// 浏览器刷新后，模拟偏好恢复默认值。
const defaultPreferences = { language: "en-US", themeMode: "system", themePreset: "blue", density: "comfortable", reduceMotion: false, notifications: { emailDigest: true, inApp: true, showSummaries: true, dailySummary: false } };
let preferences = { ...defaultPreferences, notifications: { ...defaultPreferences.notifications } };

const mockMFASecret = "MOCKMFA000000000000000000000000000";
const mockMFAIssuer = encodeURIComponent(projectMFAIssuer);

export const webuiMockRoutes: ReadonlyArray<WebUIMockRoute> = [
  { method: "GET", pattern: "/api/v1/iam/self/preferences", handler: () => preferences },
  { method: "PATCH", pattern: "/api/v1/iam/self/preferences", handler: (request) => {
    const body = (request.body ?? {}) as Record<string, unknown>;
    preferences = { ...preferences, ...body, notifications: { ...preferences.notifications, ...((body.notifications ?? {}) as Record<string, unknown>) } };
    return preferences;
  } },
  { method: "GET", pattern: "/api/v1/iam/self/mfa", handler: () => ({ registered: false }) },
  { method: "POST", pattern: "/api/v1/iam/self/mfa", handler: () => ({ secret: mockMFASecret, uri: `otpauth://totp/${mockMFAIssuer}:mock-admin?secret=${mockMFASecret}&issuer=${mockMFAIssuer}&algorithm=SHA1&digits=6&period=30` }) },
  { method: "POST", pattern: "/api/v1/iam/self/mfa/confirm", handler: () => ({ recoveryCodes: ["ABCDEF-GHIJKL", "MNOPQR-STUVWX"] }) },
  { method: "POST", pattern: "/api/v1/iam/self/mfa/disable", handler: () => undefined },
];

export default webuiMockRoutes;
