#!/usr/bin/env node
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const repoRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const manifestPath = path.join(repoRoot, 'scripts', 'docs-i18n.manifest.json');
const manifest = JSON.parse(fs.readFileSync(manifestPath, 'utf8'));
const site = String(manifest.site || '').replace(/\/+$/, '');
const errors = [];
let checks = 0;

function check(condition, message) {
  checks += 1;
  if (!condition) {
    errors.push(message);
  }
}

function docUrl(relFile) {
  const docsRoot = path.join(repoRoot, 'docs');
  const rel = path.relative(docsRoot, path.join(repoRoot, relFile)).split(path.sep).join('/');
  if (rel === 'index.html') {
    return `${site}/`;
  }
  if (rel.endsWith('/index.html')) {
    return `${site}/${rel.slice(0, -'index.html'.length)}`;
  }
  return `${site}/${rel}`;
}

function pageUrl(relFile) {
  const docsRoot = path.join(repoRoot, 'docs');
  const rel = path.relative(docsRoot, path.join(repoRoot, relFile)).split(path.sep).join('/');
  return `${site}/${rel}`;
}

function parseAttrs(tag) {
  const attrs = {};
  const re = /([A-Za-z_:][-A-Za-z0-9_:.]*)\s*=\s*"([^"]*)"/g;
  let match;
  while ((match = re.exec(tag))) {
    attrs[match[1].toLowerCase()] = match[2];
  }
  return attrs;
}

function tags(html, tagName) {
  const re = new RegExp(`<${tagName}\\b[^>]*>`, 'gi');
  return html.match(re) ?? [];
}

function htmlLang(html) {
  const htmlTag = tags(html, 'html')[0] ?? '';
  return parseAttrs(htmlTag).lang ?? '';
}

function canonicalHref(html) {
  for (const tag of tags(html, 'link')) {
    const attrs = parseAttrs(tag);
    if ((attrs.rel ?? '').toLowerCase() === 'canonical') {
      return attrs.href ?? '';
    }
  }
  return '';
}

function hreflangs(html) {
  const map = new Map();
  for (const tag of tags(html, 'link')) {
    const attrs = parseAttrs(tag);
    if ((attrs.rel ?? '').toLowerCase() === 'alternate' && attrs.hreflang && attrs.href) {
      map.set(attrs.hreflang, attrs.href);
    }
  }
  return map;
}

function hasSwitchLink(html, relFile, counterpartUrl, expectedLang) {
  const base = pageUrl(relFile);
  const counterpartPath = new URL(counterpartUrl).pathname;
  for (const tag of tags(html, 'a')) {
    const attrs = parseAttrs(tag);
    if (!attrs.href) {
      continue;
    }
    if ((attrs.lang ?? '') !== expectedLang) {
      continue;
    }
    let resolved;
    try {
      resolved = new URL(attrs.href, base);
    } catch {
      continue;
    }
    if (resolved.origin === new URL(site).origin && resolved.pathname === counterpartPath) {
      return true;
    }
  }
  return false;
}

function localLinkTargetExists(relFile, rawHref) {
  const href = rawHref.trim();
  if (!href || href.startsWith('#')) {
    return true;
  }
  if (/^(https?:|mailto:|tel:|javascript:|data:|blob:)/i.test(href) || href.startsWith('//')) {
    return true;
  }
  const clean = href.split('#')[0].split('?')[0];
  if (!clean) {
    return true;
  }
  const target = clean.startsWith('/')
    ? path.join(repoRoot, 'docs', clean.replace(/^\/+/, ''))
    : path.resolve(path.dirname(path.join(repoRoot, relFile)), clean);
  if (fs.existsSync(target)) {
    const stat = fs.statSync(target);
    if (stat.isFile()) {
      return true;
    }
    if (stat.isDirectory() && fs.existsSync(path.join(target, 'index.html'))) {
      return true;
    }
  }
  return false;
}

const sitemapPath = path.join(repoRoot, 'docs', 'sitemap.xml');
const sitemap = fs.existsSync(sitemapPath) ? fs.readFileSync(sitemapPath, 'utf8') : '';

const seenKeys = new Set();
for (const page of manifest.pages) {
  const { key, en: enFile, zh: zhFile } = page;
  check(Boolean(key && enFile && zhFile), `manifest entry is incomplete: ${JSON.stringify(page)}`);
  check(!seenKeys.has(key), `duplicate manifest key: ${key}`);
  seenKeys.add(key);

  const enPath = path.join(repoRoot, enFile);
  const zhPath = path.join(repoRoot, zhFile);
  check(fs.existsSync(enPath), `${key}: missing English page ${enFile}`);
  check(fs.existsSync(zhPath), `${key}: missing Chinese page ${zhFile}`);
  if (!fs.existsSync(enPath) || !fs.existsSync(zhPath)) {
    continue;
  }

  const enHtml = fs.readFileSync(enPath, 'utf8');
  const zhHtml = fs.readFileSync(zhPath, 'utf8');
  const enUrl = docUrl(enFile);
  const zhUrl = docUrl(zhFile);

  check(htmlLang(enHtml) === 'en', `${enFile}: expected <html lang="en">, found "${htmlLang(enHtml)}"`);
  check(htmlLang(zhHtml) === 'zh-CN', `${zhFile}: expected <html lang="zh-CN">, found "${htmlLang(zhHtml)}"`);
  check(canonicalHref(enHtml) === enUrl, `${enFile}: canonical should be ${enUrl}`);
  check(canonicalHref(zhHtml) === zhUrl, `${zhFile}: canonical should be ${zhUrl}`);

  for (const [file, html] of [
    [enFile, enHtml],
    [zhFile, zhHtml],
  ]) {
    const alternates = hreflangs(html);
    check(alternates.get('en') === enUrl, `${file}: hreflang="en" should be ${enUrl}`);
    check(alternates.get('zh-Hans') === zhUrl, `${file}: hreflang="zh-Hans" should be ${zhUrl}`);
    check(alternates.get('x-default') === enUrl, `${file}: hreflang="x-default" should be ${enUrl}`);
    check(
      alternates.size === 3,
      `${file}: expected exactly en / zh-Hans / x-default hreflang links, found ${[...alternates.keys()].join(', ')}`,
    );
  }

  check(
    hasSwitchLink(enHtml, enFile, zhUrl, 'zh-CN'),
    `${enFile}: missing visible language switch <a href="..." lang="zh-CN"> to ${zhUrl}`,
  );
  check(
    hasSwitchLink(zhHtml, zhFile, enUrl, 'en'),
    `${zhFile}: missing visible language switch <a href="..." lang="en"> to ${enUrl}`,
  );

  check(
    /"inLanguage"\s*:\s*"zh-CN"/.test(zhHtml),
    `${zhFile}: JSON-LD should include "inLanguage": "zh-CN"`,
  );
  check(sitemap.includes(`<loc>${enUrl}</loc>`), `sitemap.xml: missing ${enUrl}`);
  check(sitemap.includes(`<loc>${zhUrl}</loc>`), `sitemap.xml: missing ${zhUrl}`);

  for (const [file, html] of [
    [enFile, enHtml],
    [zhFile, zhHtml],
  ]) {
    for (const tag of [...tags(html, 'a'), ...tags(html, 'link'), ...tags(html, 'img'), ...tags(html, 'script'), ...tags(html, 'source')]) {
      const attrs = parseAttrs(tag);
      for (const attrName of ['href', 'src', 'srcset']) {
        const value = attrs[attrName];
        if (!value) {
          continue;
        }
        const candidates = attrName === 'srcset'
          ? value.split(',').map((part) => part.trim().split(/\s+/)[0])
          : [value];
        for (const candidate of candidates) {
          check(
            localLinkTargetExists(file, candidate),
            `${file}: broken local ${attrName} "${candidate}"`,
          );
        }
      }
    }
  }
}

// README language switcher and Hard Engineering status block checks.
const enReadmePath = path.join(repoRoot, 'README.md');
const zhReadmePath = path.join(repoRoot, 'README.zh-CN.md');
check(fs.existsSync(enReadmePath), 'missing README.md');
check(fs.existsSync(zhReadmePath), 'missing README.zh-CN.md');
if (fs.existsSync(enReadmePath) && fs.existsSync(zhReadmePath)) {
  const enReadme = fs.readFileSync(enReadmePath, 'utf8');
  const zhReadme = fs.readFileSync(zhReadmePath, 'utf8');
  check(enReadme.includes('README.zh-CN.md'), 'README.md: missing link to README.zh-CN.md');
  check(zhReadme.includes('README.md'), 'README.zh-CN.md: missing link to README.md');
  check(/No hype\. Hard engineering\./i.test(enReadme), 'README.md: missing Hard Engineering status block');
  check(/Hard Engineering|硬核工程/i.test(zhReadme), 'README.zh-CN.md: missing Hard Engineering status block');
}

if (errors.length > 0) {
  console.error(`docs i18n check failed (${errors.length} issue(s)):`);
  for (const error of errors) {
    console.error(`  - ${error}`);
  }
  process.exit(1);
}

console.log(
  `docs i18n check passed: ${manifest.pages.length} page pairs, README language switch, hreflang/canonical/sitemap/local links (${checks} checks)`,
);
