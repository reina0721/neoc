'use client';

import { CategoryPage, SETTINGS_CATEGORIES } from '../../src/settings-layout-shell';
import { NotificationsSection } from '../../src/category-sections';

const meta = SETTINGS_CATEGORIES.find((item) => item.shortId === 'notifications')!;

export default function SettingsPage() {
  return <CategoryPage meta={meta} renderSection={(ctx) => <NotificationsSection ctx={ctx} />} />;
}
