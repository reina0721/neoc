'use client';

/**
 * settings —— 内页 Shell（SET-011 持久化布局壳）。
 *
 * Next App Router layout：跨 /settings 子路由 client 导航**不重挂载**——侧边栏
 * （固定顶部搜索 + 分组分类导航）、PageHeader 与偏好订阅只在壳层装配一次；
 * 分类切换仅替换右侧 {children}（各 page 只渲染对应分类区段），不闪烁/不重建壳。
 *
 * 结构：Page > PageHeader(当前分类名 + 分类恢复 + 恢复全部默认 + 失败横幅) >
 * SettingsLayout(左 SettingsSidebar + 右 SettingsShellProvider{children})。
 */
import { usePathname } from 'next/navigation';
import { ContentSwapTransition } from '@community-go/ui-adapter/content-swap-transition';
import { Page } from '@community-go/surface-foundation/layout';
import { SettingsLayout } from '@community-go/surface-foundation/detail-settings';
import type { ReactNode } from 'react';

import {
  appearanceMeta,
  SETTINGS_CATEGORIES,
  SettingsCategoryHeader,
  SettingsContentFrame,
  SettingsShellProvider,
  SettingsSidebar,
  useSettingsPersistReport,
  useSettingsPreferences,
  type SettingsCategoryMeta,
} from '../src/settings-layout-shell';

/** 由当前 pathname 解析活动分类（/settings → appearance；/settings/<shortId> → 对应）。 */
function resolveActiveMeta(pathname: string): SettingsCategoryMeta {
  const segment = pathname.replace(/^\/settings\/?/, '');
  if (segment === '') return appearanceMeta;
  const match = SETTINGS_CATEGORIES.find((meta) => meta.shortId === segment);
  return match ?? appearanceMeta;
}

export default function SettingsShellLayout({ children }: Readonly<{ children: ReactNode }>) {
  const pathname = usePathname();
  const activeMeta = resolveActiveMeta(pathname);
  const preferences = useSettingsPreferences();
  const { banner, setLastResult, ctxFor } = useSettingsPersistReport();
  const ctx = ctxFor(preferences);

  return (
    <div className="min-w-0">
      <Page>
        <SettingsCategoryHeader meta={activeMeta} onResult={setLastResult} />
        <SettingsLayout navigation={<SettingsSidebar active={activeMeta.categoryKey} />}>
          <SettingsContentFrame banner={banner}>
            <SettingsShellProvider ctx={ctx}>
              {/* 右侧内容区跨分类淡入更新；壳（头部/侧边栏/Provider）保持静止。 */}
              <ContentSwapTransition contentKey={pathname}>{children}</ContentSwapTransition>
            </SettingsShellProvider>
          </SettingsContentFrame>
        </SettingsLayout>
      </Page>
    </div>
  );
}
