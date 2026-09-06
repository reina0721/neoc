'use client';

import { useFrontendTranslation } from '@community-go/i18n';
import {
  usePreferencesPort,
  type PersistResult,
  type PreferencesPort,
} from '@community-go/plugin-framework/preferences';
import type { Preferences } from '@community-go/surface/preferences-model';
import { SettingsLayout } from '@community-go/surface-foundation/detail-settings';
import { Page, PageHeader, Section } from '@community-go/surface-foundation/layout';
import { AlertBanner } from '@community-go/ui-adapter/feedback';
import { RadioGroupField } from '@community-go/ui-adapter/form-field';
import { TextLink } from '@community-go/ui-adapter/navigation';
import { Panel } from '@community-go/ui-adapter/panel';
import { SearchBox } from '@community-go/ui-adapter/search-box';
import { TriangleAlert } from 'lucide-react';
import { useEffect, useState, useSyncExternalStore } from 'react';

import {
  AccessibilitySection,
  ActionPreferencesSection,
  DataDisplaySection,
  LocaleRegionSection,
  NavigationSection,
  NotificationsSection,
  ShortcutsSection,
} from '../src/category-sections';
import { RestoreAllButton, RestoreCategoryButton } from '../src/restore-defaults';
import {
  normalizeSearchTerm,
  searchSettings,
  SETTINGS_INDEX,
  type SettingsEntry,
} from '../src/settings-index';

function subscribePreferences(port: ReturnType<typeof usePreferencesPort<Preferences>>) {
  return (onChange: () => void) => port.subscribe(onChange);
}

function readPreferences(port: ReturnType<typeof usePreferencesPort<Preferences>>) {
  return () => port.getSnapshot();
}

/** 把分类字段更新写成 patch（值已由控件选项限定为模型联合）。 */
function categoryPatch(field: string, value: string): Partial<Preferences['appearance']> {
  return { [field]: value } as Partial<Preferences['appearance']>;
}

export default function SettingsPage() {
  const { t } = useFrontendTranslation();
  const port = usePreferencesPort<Preferences>();
  const preferences = useSyncExternalStore(
    subscribePreferences(port),
    readPreferences(port),
    readPreferences(port),
  );
  const appearance = preferences.appearance;
  const [lastResult, setLastResult] = useState<PersistResult | null>(null);
  const [lastApply, setLastApply] = useState<(() => PersistResult) | null>(null);

  const apply = (field: string, value: string) => {
    const run = () => port.updateCategory('appearance', categoryPatch(field, value));
    const result = run();
    setLastApply(() => run);
    setLastResult(result);
  };

  // 统一持久化失败呈现：所有分类控件（switchRow/Radio/Select）与恢复按钮经
  // reportingPort 上报 PersistResult —— 失败时显示"未保存到此浏览器" + 允许重试
  // （会话效果保留；重试 = 重放上次操作）。Appearance 用 apply 走同一条呈现。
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

  const ctx = { port: reportingPort, prefs: preferences };

  // 设置搜索：查询非空时经 settings-index 匹配（名称/说明/分类 + 同义词），
  // 结果可定位（滚动 + 聚焦）到对应分类区段；清空恢复全部分类。
  const [searchQuery, setSearchQuery] = useState('');
  const categoryToSectionId: Record<string, string> = {
    appearance: 'appearance',
    navigation: 'navigation',
    dataDisplay: 'data-display',
    actionPreferences: 'actions',
    localeRegion: 'locale',
    notifications: 'notifications',
    accessibility: 'accessibility',
    shortcuts: 'shortcuts',
  };
  const resolveEntryText = (key: string) => {
    const resolved = t(key);
    return typeof resolved === 'string' ? resolved : key;
  };
  const searchResults = searchSettings(searchQuery, resolveEntryText);
  const locateEntry = (entry: SettingsEntry) => {
    const sectionId = categoryToSectionId[entry.category];
    const target = sectionId ? document.getElementById(sectionId) : null;
    if (target) {
      target.scrollIntoView({ behavior: 'smooth', block: 'start' });
      target.focus({ preventScroll: true });
    }
  };
  const searching = normalizeSearchTerm(searchQuery) !== '';

  const navSections: ReadonlyArray<{ id: string; label: string }> = [
    { id: 'appearance', label: t('settings.categories.appearance') },
    { id: 'navigation', label: t('settings.categories.navigation') },
    { id: 'data-display', label: t('settings.categories.dataDisplay') },
    { id: 'actions', label: t('settings.categories.actionPreferences') },
    { id: 'locale', label: t('settings.categories.localeRegion') },
    { id: 'notifications', label: t('settings.categories.notifications') },
    { id: 'accessibility', label: t('settings.categories.accessibility') },
    { id: 'shortcuts', label: t('settings.categories.shortcuts') },
  ];

  // 深链定位：/settings?category=<id>&setting=<fieldId> 直达（静态 deep-link；
  // 页面内分类切换走左侧 hash 锚点，不依赖本 effect）。
  useEffect(() => {
    if (typeof window === 'undefined') return;
    const params = new URLSearchParams(window.location.search);
    const category = params.get('category');
    const setting = params.get('setting');
    // 等一帧确保区段已挂载（hydration 后）。
    const frame = requestAnimationFrame(() => {
      if (category) {
        const sectionId = categoryToSectionId[category];
        const target = sectionId ? document.getElementById(sectionId) : null;
        if (target) {
          target.scrollIntoView({ behavior: 'smooth', block: 'start' });
          (target as HTMLElement).focus({ preventScroll: true });
        }
        return;
      }
      if (setting) {
        // setting → 经搜索目录定位到所属分类区段。
        const hit = SETTINGS_INDEX.find((entry) => entry.fieldId === setting);
        if (hit) locateEntry(hit);
      }
    });
    return () => cancelAnimationFrame(frame);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  return (
    <Page>
      <PageHeader
        actions={<RestoreAllButton onResult={setLastResult} />}
        eyebrow={t('settings.eyebrow')}
        title={t('settings.title')}
        description={t('settings.description')}
      />
      {lastResult && !lastResult.ok ? (
        <AlertBanner
          actionLabel={t('settings.retry')}
          description={t('settings.notSavedDescription')}
          icon={<TriangleAlert className="size-4" />}
          onAction={() => {
            if (lastApply) setLastResult(lastApply());
          }}
          title={t('settings.notSaved')}
          tone="warning"
        />
      ) : null}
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
                    <li key={`${entry.category}.${entry.fieldId}`}>
                      <button
                        className="flex w-full items-center justify-between gap-3 rounded-control px-3 py-2 text-start text-sm outline-none hover:bg-surface-muted focus-visible:ring-2 focus-visible:ring-focus-ring"
                        onClick={() => locateEntry(entry)}
                        type="button"
                      >
                        <span className="min-w-0 font-medium text-ink">
                          {resolveEntryText(entry.nameKey)}
                        </span>
                        <span className="shrink-0 text-xs text-ink-muted">
                          {resolveEntryText(entry.categoryLabelKey)}
                        </span>
                      </button>
                    </li>
                  ))}
                </ul>
              </>
            )}
          </div>
        ) : null}
      </Panel>
      <SettingsLayout
        navigation={
          <Panel className="p-3">
            <nav aria-label={t('settings.title')} className="grid gap-1">
              {navSections.map((section) => (
                <TextLink href={`#${section.id}`} key={section.id} tone="neutral">
                  {section.label}
                </TextLink>
              ))}
            </nav>
          </Panel>
        }
      >
        <Section
          action={
            <RestoreCategoryButton
              category="appearance"
              categoryLabel={t('settings.categories.appearance')}
              onResult={setLastResult}
            />
          }
          id="appearance"
          title={t('settings.categories.appearance')}
        >
          <div className="grid gap-6 p-5">
            <RadioGroupField
              hint={t('settings.appearance.themeModeDescription')}
              label={t('settings.appearance.themeMode')}
              options={[
                {
                  description: t('settings.appearance.themeFollowSystem'),
                  label: t('settings.appearance.themeSystem'),
                  value: 'system',
                },
                { label: t('settings.appearance.themeLight'), value: 'light' },
                { label: t('settings.appearance.themeDark'), value: 'dark' },
              ]}
              value={appearance.themeMode}
              onValueChange={(value) => apply('themeMode', value)}
            />
            <RadioGroupField
              hint={t('settings.appearance.accentDescription')}
              label={t('settings.appearance.accent')}
              options={[
                { label: t('settings.appearance.accentPurple'), value: 'purple' },
                { label: t('settings.appearance.accentBlue'), value: 'blue' },
                { label: t('settings.appearance.accentGreen'), value: 'green' },
                { label: t('settings.appearance.accentOrange'), value: 'orange' },
              ]}
              value={appearance.accent}
              onValueChange={(value) => apply('accent', value)}
            />
            <RadioGroupField
              hint={t('settings.appearance.densityDescription')}
              label={t('settings.appearance.density')}
              options={[
                { label: t('settings.appearance.densityCompact'), value: 'compact' },
                { label: t('settings.appearance.densityStandard'), value: 'standard' },
                { label: t('settings.appearance.densityComfortable'), value: 'comfortable' },
              ]}
              value={appearance.density}
              onValueChange={(value) => apply('density', value)}
            />
            <RadioGroupField
              hint={t('settings.appearance.fontScaleDescription')}
              label={t('settings.appearance.fontScale')}
              options={[
                { label: t('settings.appearance.fontSmall'), value: 'small' },
                { label: t('settings.appearance.fontStandard'), value: 'standard' },
                { label: t('settings.appearance.fontLarge'), value: 'large' },
              ]}
              value={appearance.fontScale}
              onValueChange={(value) => apply('fontScale', value)}
            />
            <RadioGroupField
              hint={t('settings.appearance.contentWidthDescription')}
              label={t('settings.appearance.contentWidth')}
              options={[
                { label: t('settings.appearance.widthAuto'), value: 'auto' },
                { label: t('settings.appearance.widthStandard'), value: 'standard' },
                { label: t('settings.appearance.widthWide'), value: 'wide' },
              ]}
              value={appearance.contentWidth}
              onValueChange={(value) => apply('contentWidth', value)}
            />
            <RadioGroupField
              hint={t('settings.appearance.motionDescription')}
              label={t('settings.appearance.motion')}
              options={[
                { label: t('settings.appearance.motionSystem'), value: 'system' },
                { label: t('settings.appearance.motionStandard'), value: 'standard' },
                { label: t('settings.appearance.motionReduced'), value: 'reduced' },
              ]}
              value={appearance.motion}
              onValueChange={(value) => apply('motion', value)}
            />
            <RadioGroupField
              hint={t('settings.appearance.contrastDescription')}
              label={t('settings.appearance.contrast')}
              options={[
                { label: t('settings.appearance.contrastSystem'), value: 'system' },
                { label: t('settings.appearance.contrastStandard'), value: 'standard' },
                { label: t('settings.appearance.contrastHigh'), value: 'high' },
              ]}
              value={appearance.contrast}
              onValueChange={(value) => apply('contrast', value)}
            />
          </div>
        </Section>
        <Section
          action={
            <RestoreCategoryButton
              category="navigation"
              categoryLabel={t('settings.categories.navigation')}
              onResult={setLastResult}
            />
          }
          id="navigation"
          title={t('settings.categories.navigation')}
        >
          <NavigationSection ctx={ctx} />
        </Section>
        <Section
          action={
            <RestoreCategoryButton
              category="dataDisplay"
              categoryLabel={t('settings.categories.dataDisplay')}
              onResult={setLastResult}
            />
          }
          id="data-display"
          title={t('settings.categories.dataDisplay')}
        >
          <DataDisplaySection ctx={ctx} />
        </Section>
        <Section
          action={
            <RestoreCategoryButton
              category="actionPreferences"
              categoryLabel={t('settings.categories.actionPreferences')}
              onResult={setLastResult}
            />
          }
          id="actions"
          title={t('settings.categories.actionPreferences')}
        >
          <ActionPreferencesSection ctx={ctx} />
        </Section>
        <Section
          action={
            <RestoreCategoryButton
              category="localeRegion"
              categoryLabel={t('settings.categories.localeRegion')}
              onResult={setLastResult}
            />
          }
          id="locale"
          title={t('settings.categories.localeRegion')}
        >
          <LocaleRegionSection ctx={ctx} />
        </Section>
        <Section
          action={
            <RestoreCategoryButton
              category="notifications"
              categoryLabel={t('settings.categories.notifications')}
              onResult={setLastResult}
            />
          }
          id="notifications"
          title={t('settings.categories.notifications')}
        >
          <NotificationsSection ctx={ctx} />
        </Section>
        <Section
          action={
            <RestoreCategoryButton
              category="accessibility"
              categoryLabel={t('settings.categories.accessibility')}
              onResult={setLastResult}
            />
          }
          id="accessibility"
          title={t('settings.categories.accessibility')}
        >
          <AccessibilitySection ctx={ctx} />
        </Section>
        <Section
          action={
            <RestoreCategoryButton
              category="shortcuts"
              categoryLabel={t('settings.categories.shortcuts')}
              onResult={setLastResult}
            />
          }
          id="shortcuts"
          title={t('settings.categories.shortcuts')}
        >
          <ShortcutsSection ctx={ctx} />
        </Section>
      </SettingsLayout>
    </Page>
  );
}
