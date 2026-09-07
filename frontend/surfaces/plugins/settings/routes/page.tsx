'use client';

import { CategoryPage, appearanceMeta } from '../src/settings-layout-shell';
import { AppearanceSection } from '../src/category-sections';

/**
 * settings 默认页（/settings）：打开设置直接进入外观分类（默认分类，canonical 居根）。
 * 外观即默认分类——无索引中间页；每分类页共享搜索/恢复全部默认（见 CategoryPage）。
 */
export default function SettingsDefaultPage() {
  return (
    <CategoryPage meta={appearanceMeta} renderSection={(ctx) => <AppearanceSection ctx={ctx} />} />
  );
}
