// persona-omv-login.cjs -- the headless-browser half of scripts/e2e/persona.sh
// (#141, owner decision 92b): load the nas persona's login page the way a
// visitor does, type a username and password, press Enter, and check what
// the page shows. Run inside the Playwright image on the compose network:
//
//   node persona-omv-login.cjs http://<canary> <username> <password>
//
// CommonJS on purpose: `require('playwright')` resolves through NODE_PATH,
// which is how scripts/e2e/live-check.sh mounts the modules.
//
// Exit 0 only when ALL hold:
//   - the page title is "openmediavault Workbench";
//   - no request failed except OMV's own POST /rpc.php login (the shim has
//     to pass the attempt on to OpenCanary and the page then shows OMV's own
//     failed-login response, HTTP 400), so route-config.json and
//     i18n/en_GB.json and every asset answered 2xx/3xx;
//   - the page shows "Incorrect username or password.".
// What the lure logged (an http login alert carrying the username) is
// checked by persona.sh against birdcage's API, not here.
const { chromium } = require('playwright');

const [base, username, password] = process.argv.slice(2);
if (!base || !username || !password) {
  console.error('usage: persona-omv-login.cjs <base-url> <username> <password>');
  process.exit(2);
}

(async () => {
  const problems = [];
  const failed = [];
  const browser = await chromium.launch();
  try {
    const page = await browser.newPage({ viewport: { width: 1280, height: 800 } });
    page.on('response', (r) => {
      const u = new URL(r.url());
      if (r.status() >= 400 && !(r.request().method() === 'POST' && u.pathname === '/rpc.php')) {
        failed.push(`${r.request().method()} ${u.pathname} ${r.status()}`);
      }
    });
    page.on('requestfailed', (r) => failed.push(`${r.method()} ${new URL(r.url()).pathname} ${r.failure() && r.failure().errorText}`));

    await page.goto(base + '/', { waitUntil: 'networkidle' });
    const title = await page.title();
    if (title !== 'openmediavault Workbench') problems.push(`title is "${title}", want "openmediavault Workbench"`);

    await page.fill('input[formcontrolname=username], input[type=text]', username);
    await page.fill('input[type=password]', password);
    await page.keyboard.press('Enter');
    try {
      await page.getByText('Incorrect username or password.').first().waitFor({ timeout: 15000 });
    } catch (e) {
      problems.push('the page never showed "Incorrect username or password."');
    }
    if (failed.length) problems.push('failing requests: ' + failed.join(', '));
  } catch (e) {
    problems.push('browser run failed: ' + String(e.message).slice(0, 300));
  } finally {
    await browser.close();
  }
  if (problems.length) {
    console.error(problems.join('\n'));
    process.exit(1);
  }
  console.log('login page ok: title, no failing requests, failed-login message shown');
})();
