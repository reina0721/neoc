import { expect, test } from '@playwright/test';

/** 每个分类子路由应可达、PageHeader 为该分类标题、左导航对应项 active。 */
const CASES: ReadonlyArray<{
  path: string;
  heading: string;
  control: ReadonlyArray<{ kind: 'radiogroup' | 'switch' | 'select'; name: string | RegExp }>;
}> = [
  {
    path: '/settings',
    heading: '外观',
    control: [{ kind: 'radiogroup', name: '主题模式' }],
  },
  {
    path: '/settings/navigation',
    heading: '导航',
    control: [{ kind: 'switch', name: '记住展开的侧栏菜单' }],
  },
  {
    path: '/settings/data-display',
    heading: '数据展示',
    control: [{ kind: 'radiogroup', name: /表格密度|默认每页数量/ }],
  },
  {
    path: '/settings/actions',
    heading: '操作偏好',
    control: [{ kind: 'radiogroup', name: /编辑成功后去向|默认详情展示模式/ }],
  },
  {
    path: '/settings/locale',
    heading: '语言与地区',
    control: [{ kind: 'radiogroup', name: '界面语言' }],
  },
  {
    path: '/settings/notifications',
    heading: '通知',
    control: [{ kind: 'switch', name: '应用内通知' }],
  },
  {
    path: '/settings/accessibility',
    heading: '可访问性',
    control: [{ kind: 'switch', name: '增强焦点轮廓' }],
  },
  {
    path: '/settings/shortcuts',
    heading: '快捷键',
    control: [{ kind: 'switch', name: '启用快捷键' }],
  },
];

for (const entry of CASES) {
  test(`${entry.heading}独立页：${entry.path} 可达且左导航 active`, async ({ page }) => {
    await page.goto(entry.path);
    await expect(page.locator('html')).toHaveAttribute('data-hydrated', 'true');
    await expect(page.getByRole('heading', { level: 1 })).toContainText(entry.heading);
    for (const c of entry.control) {
      const locator =
        c.kind === 'radiogroup'
          ? page.getByRole('radiogroup', { name: c.name })
          : c.kind === 'switch'
            ? page.getByRole('switch', { name: c.name })
            : page.getByRole('combobox', { name: c.name });
      await expect(locator.first()).toBeVisible();
    }
    // 左导航当前项高亮。
    await expect(page.getByRole('link', { name: entry.heading, exact: true })).toHaveAttribute(
      'class',
      /bg-brand-soft/,
    );
    // 刷新保持（独立 URL）。
    await page.reload();
    await expect(page.locator('html')).toHaveAttribute('data-hydrated', 'true');
    await expect(page.getByRole('heading', { level: 1 })).toContainText(entry.heading);
  });
}

test('左导航含全部 8 分类（外观=根），点击可跳转', async ({ page }) => {
  await page.goto('/settings');
  await expect(page.locator('html')).toHaveAttribute('data-hydrated', 'true');
  const nav = page.getByRole('navigation', { name: '设置分类' });
  const headings = [
    '外观',
    '导航',
    '数据展示',
    '操作偏好',
    '语言与地区',
    '通知',
    '可访问性',
    '快捷键',
  ];
  for (const heading of headings) {
    await expect(nav.getByRole('link', { name: heading, exact: true })).toBeVisible();
  }
  // 外观(根) active；点导航分类跳子路由。
  await expect(nav.getByRole('link', { name: '外观', exact: true })).toHaveAttribute(
    'class',
    /bg-brand-soft/,
  );
  await nav.getByRole('link', { name: '导航', exact: true }).click();
  await expect(page).toHaveURL(/\/settings\/navigation/);
});
