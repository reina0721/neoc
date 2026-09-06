'use client';

/**
 * settings —— 分类页共享壳（SET-009：八分类各自独立页面）。
 *
 * - `SETTINGS_CATEGORIES`：单一映射表（短路由 id ↔ preferences-model 分类 key ↔
 *   i18n 分类 label key）。索引页与 8 个分类页共用，避免各页自建映射。
 * - `SettingsCategoryNav`：SettingsLayout 左栏分类导航（RouteLink 指向各子路由，
 *   当前分类 active 高亮；RouteLink 经 Plugin Navigation Port 解析 href，不手写 URL）。
 * - `useSettingsPersistReport`：统一持久化失败呈现（reportingPort + lastResult +
 *   lastApply + notSaved AlertBanner + 重试）——从旧单页抽出，每页一个实例。
 */
import { useFrontendTranslation } from '@community-go/i18n';
import {
  usePreferencesPort,
  type PersistResult,
  type PreferencesPort,
} from '@community-go/plugin-framework/preferences';
import { route, RouteLink } from '@community-go/plugin-framework/plugin';
import type { Preferences } from '@community-go/surface/preferences-model';
import { Page, PageHeader } from '@community-go/surface-foundation/layout';
import { SettingsLayout } from '@community-go/surface-foundation/detail-settings';
import { AlertBanner } from '@community-go/ui-adapter/feedback';
import { Panel } from '@community-go/ui-adapter/panel';
import { TriangleAlert } from 'lucide-react';
import { useState, useSyncExternalStore, type ReactNode } from 'react';

import type { Ctx } from './category-sections';
import { RestoreCategoryButton } from './restore-defaults';

/** 短路由 id → 分类元数据（单一映射权威；与 routes/<shortId>/page.tsx 对应）。 */
interface SettingsCategoryMetaInner {
  /** 子路由短 id（= 文件树目录名 = routeId 后缀）。 */
  shortId: string;
  /** preferences-model 分类 key（updateCategory/resetCategory 用）。 */
  categoryKey: keyof Preferences;
  /** i18n settings.categories.* label key。 */
  labelKey: string;
}

export type SettingsCategoryMeta = Readonly<SettingsCategoryMetaInner>;

export const SETTINGS_CATEGORIES: readonly SettingsCategoryMeta[] = [
  { shortId: 'appearance', categoryKey: 'appearance', labelKey: 'settings.categories.appearance' },
  { shortId: 'navigation', categoryKey: 'navigation', labelKey: 'settings.categories.navigation' },
  {
    shortId: 'data-display',
    categoryKey: 'dataDisplay',
    labelKey: 'settings.categories.dataDisplay',
  },
  {
    shortId: 'actions',
    categoryKey: 'actionPreferences',
    labelKey: 'settings.categories.actionPreferences',
  },
  {
    shortId: 'locale',
    categoryKey: 'localeRegion',
    labelKey: 'settings.categories.localeRegion',
  },
  {
    shortId: 'notifications',
    categoryKey: 'notifications',
    labelKey: 'settings.categories.notifications',
  },
  {
    shortId: 'accessibility',
    categoryKey: 'accessibility',
    labelKey: 'settings.categories.accessibility',
  },
  { shortId: 'shortcuts', categoryKey: 'shortcuts', labelKey: 'settings.categories.shortcuts' },
] as const;

/** 由 preferences-model 分类 key 找短路由 id。 */
export function shortIdOfCategory(category: string): string | undefined {
  return SETTINGS_CATEGORIES.find((meta) => meta.categoryKey === category)?.shortId;
}

/** 分类左导航（SettingsLayout navigation slot）。active = 当前分类模型 key。 */
export function SettingsCategoryNav({ active }: Readonly<{ active: string | null }>) {
  const { t } = useFrontendTranslation();
  return (
    <Panel className="p-3">
      <nav aria-label={t('settings.navLabel')} className="grid gap-1">
        {SETTINGS_CATEGORIES.map((meta) => {
          const isActive = active === meta.categoryKey;
          return (
            <RouteLink
              ariaLabel={t(meta.labelKey)}
              className={`flex w-full items-center gap-2 rounded-control px-3 py-2 text-sm outline-none transition-colors focus-visible:ring-2 focus-visible:ring-focus-ring ${
                isActive
                  ? 'bg-brand-soft/60 font-semibold text-brand'
                  : 'text-ink-muted hover:bg-surface-muted hover:text-ink'
              }`}
              key={meta.shortId}
              target={route(`settings.${meta.shortId}`)}
            >
              {t(meta.labelKey)}
            </RouteLink>
          );
        })}
      </nav>
    </Panel>
  );
}

/** 页面统一持久化失败呈现：返回包装后的 reportingPort、ctx 工厂与失败状态/重试动作。 */
export function useSettingsPersistReport(): {
  reportingPort: PreferencesPort<Preferences>;
  banner: ReactNode;
  /** 由响应式 prefs 构造分类区段 ctx（页面用 useSyncExternalStore 订阅）。 */
  ctxFor: (prefs: Preferences) => Ctx;
} {
  const { t } = useFrontendTranslation();
  const port = usePreferencesPort<Preferences>();
  const [lastResult, setLastResult] = useState<PersistResult | null>(null);
  const [lastApply, setLastApply] = useState<(() => PersistResult) | null>(null);

  const reportingPort: PreferencesPort<Preferences> = {
    getSnapshot: port.getSnapshot.bind(port),
    subscribe: port.subscribe.bind(port),
    updateCategory: (category, patch) => {
      const run = () => port.updateCategory(category, patch);
      const result = run();
      setLastApply(() => run);
      setLastResult(result);
      return result;
    },
    resetCategory: (category) => {
      const run = () => port.resetCategory(category);
      const result = run();
      setLastApply(() => run);
      setLastResult(result);
      return result;
    },
    resetAll: () => {
      const run = () => port.resetAll();
      const result = run();
      setLastApply(() => run);
      setLastResult(result);
      return result;
    },
  };

  const banner =
    lastResult && !lastResult.ok ? (
      <AlertBanner
        actionLabel={t('settings.retry')}
        description={t('settings.notSavedDescription')}
        icon={<TriangleAlert className="size-4" aria-hidden="true" />}
        onAction={() => {
          if (lastApply) setLastResult(lastApply());
        }}
        title={t('settings.notSaved')}
        tone="warning"
      />
    ) : null;

  const ctxFor = (prefs: Preferences): Ctx => ({ port: reportingPort, prefs });
  return { reportingPort, banner, ctxFor };
}

/** 内容包裹（分类页统一布局：banner + 可选 children）。 */
export function SettingsContentFrame({
  banner,
  children,
}: Readonly<{ banner?: ReactNode; children: ReactNode }>) {
  return (
    <div className="min-w-0 space-y-5">
      {banner}
      {children}
    </div>
  );
}

/** 单个分类页（8 个子路由共用）：PageHeader(title=分类名, action=分类恢复) +
 * SettingsLayout(左分类导航 + 分类区段内容)。props.renderSection(ctx) 由路由页传入
 * 对应 XxxSection（ctx 以响应式 prefs 构造，改动经 reportingPort 上报）。
 */
export function CategoryPage({
  meta,
  renderSection,
}: Readonly<{
  meta: SettingsCategoryMeta;
  renderSection: (ctx: Ctx) => ReactNode;
}>) {
  const { t } = useFrontendTranslation();
  const { reportingPort, banner, ctxFor } = useSettingsPersistReport();
  const preferences = useSyncExternalStore(
    reportingPort.subscribe,
    reportingPort.getSnapshot,
    reportingPort.getSnapshot,
  );
  return (
    <Page>
      <PageHeader
        actions={
          <RestoreCategoryButton category={meta.categoryKey} categoryLabel={t(meta.labelKey)} />
        }
        eyebrow={t('settings.eyebrow')}
        title={t(meta.labelKey)}
        description={t(`settings.categoryIntro.${meta.shortId}`)}
      />
      <SettingsLayout navigation={<SettingsCategoryNav active={meta.categoryKey} />}>
        {banner}
        {renderSection(ctxFor(preferences))}
      </SettingsLayout>
    </Page>
  );
}
