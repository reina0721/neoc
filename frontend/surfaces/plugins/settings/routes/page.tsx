'use client';

import { useFrontendTranslation } from '@community-go/i18n';
import { route, RouteLink } from '@community-go/plugin-framework/plugin';
import { Page, PageHeader } from '@community-go/surface-foundation/layout';
import { SettingsLayout } from '@community-go/surface-foundation/detail-settings';
import { Panel } from '@community-go/ui-adapter/panel';
import { SearchBox } from '@community-go/ui-adapter/search-box';
import { useState } from 'react';

import { RestoreAllButton } from '../src/restore-defaults';
import {
  SETTINGS_CATEGORIES,
  useSettingsPersistReport,
  SettingsContentFrame,
} from '../src/settings-layout-shell';
import { normalizeSearchTerm, searchSettings, type SettingsEntry } from '../src/settings-index';

/**
 * settings 索引页（/settings）：左侧分类导航 + 右侧 8 个分类入口卡；顶部搜索跨全目录，
 * 命中结果点击 → 跳对应分类子路由（?setting= 定位）。恢复全部默认在此页。
 * 每个分类的实际控件在其独立子路由 /settings/<category>。
 */

/** 渲染入口卡：分类标题 + 简介，点击进入对应分类页。 */
function CategoryEntryCard({ meta }: Readonly<{ meta: (typeof SETTINGS_CATEGORIES)[number] }>) {
  const { t } = useFrontendTranslation();
  return (
    <RouteLink
      className="flex flex-col gap-1 rounded-panel border border-border bg-surface p-5 outline-none transition-colors hover:bg-surface-muted focus-visible:ring-2 focus-visible:ring-focus-ring"
      target={route(`settings.${meta.shortId}`)}
    >
      <span className="font-semibold text-ink">{t(meta.labelKey)}</span>
      <span className="text-sm leading-6 text-ink-muted">
        {t(`settings.categoryIntro.${meta.shortId}`)}
      </span>
    </RouteLink>
  );
}

/** 搜索结果行：点击跳转对应分类子路由（该设置在分类页内可见）。 */
function SearchResultRow({ entry }: Readonly<{ entry: SettingsEntry }>) {
  const { t } = useFrontendTranslation();
  const meta = SETTINGS_CATEGORIES.find((item) => item.categoryKey === entry.category);
  if (!meta) return null;
  return (
    <li>
      <RouteLink
        ariaLabel={t(entry.nameKey)}
        className="flex w-full items-center justify-between gap-3 rounded-control px-3 py-2 text-start text-sm outline-none hover:bg-surface-muted focus-visible:ring-2 focus-visible:ring-focus-ring"
        target={route(`settings.${meta.shortId}`)}
      >
        <span className="min-w-0 font-medium text-ink">{t(entry.nameKey)}</span>
        <span className="shrink-0 text-xs text-ink-muted">{t(entry.categoryLabelKey)}</span>
      </RouteLink>
    </li>
  );
}

export default function SettingsIndexPage() {
  const { t } = useFrontendTranslation();
  const { banner } = useSettingsPersistReport();
  const [searchQuery, setSearchQuery] = useState('');
  const resolveEntryText = (key: string) => {
    const resolved = t(key);
    return typeof resolved === 'string' ? resolved : key;
  };
  const searchResults = searchSettings(searchQuery, resolveEntryText);
  const searching = normalizeSearchTerm(searchQuery) !== '';

  return (
    <Page>
      <PageHeader
        actions={<RestoreAllButton />}
        eyebrow={t('settings.eyebrow')}
        title={t('settings.title')}
        description={t('settings.description')}
      />
      <Panel aria-label={t('settings.searchLabel')} className="p-4">
        <SearchBox
          label={t('settings.searchLabel')}
          placeholder={t('settings.searchPlaceholder')}
          value={searchQuery}
          onValueChange={setSearchQuery}
        />
        {searching ? (
          <div className="mt-3">
            {searchResults.entries.length === 0 ? (
              <p className="px-1 text-sm text-ink-muted">
                {t('settings.searchEmpty')} · {t('settings.searchNoResultsDescription')}
              </p>
            ) : (
              <>
                <p className="px-1 text-xs font-semibold text-ink-muted">
                  {t('settings.searchResults')}
                </p>
                <ul className="mt-1 grid gap-1">
                  {searchResults.entries.map((entry) => (
                    <SearchResultRow entry={entry} key={`${entry.category}.${entry.fieldId}`} />
                  ))}
                </ul>
              </>
            )}
          </div>
        ) : null}
      </Panel>
      <SettingsLayout navigation={<SettingsIndexNav />}>
        <SettingsContentFrame banner={banner}>
          <div className="grid gap-4 sm:grid-cols-2">
            {SETTINGS_CATEGORIES.map((meta) => (
              <CategoryEntryCard key={meta.shortId} meta={meta} />
            ))}
          </div>
        </SettingsContentFrame>
      </SettingsLayout>
    </Page>
  );
}

/** 索引页左导航：导航到各分类子路由（无 active 高亮）。 */
function SettingsIndexNav() {
  const { t } = useFrontendTranslation();
  return (
    <Panel className="p-3">
      <nav aria-label={t('settings.navLabel')} className="grid gap-1">
        {SETTINGS_CATEGORIES.map((meta) => (
          <RouteLink
            className="flex w-full items-center gap-2 rounded-control px-3 py-2 text-sm text-ink-muted outline-none transition-colors hover:bg-surface-muted hover:text-ink focus-visible:ring-2 focus-visible:ring-focus-ring"
            key={meta.shortId}
            target={route(`settings.${meta.shortId}`)}
          >
            {t(meta.labelKey)}
          </RouteLink>
        ))}
      </nav>
    </Panel>
  );
}
