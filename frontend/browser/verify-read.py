"""Offline T4 read UI check; no host, provider, credentials or browser storage."""
import functools
import http.server
import os
import pathlib
import subprocess
import tempfile
import threading
import uuid

ROOT = pathlib.Path(__file__).resolve().parents[2]
SESSION = "gt4-" + uuid.uuid4().hex[:6]


def temporary_root():
    volume = pathlib.Path("/Volumes/RootKernel")
    mounted = " on /Volumes/RootKernel (" in subprocess.check_output(["/sbin/mount"], text=True)
    if mounted and os.access(volume, os.W_OK):
        root = volume / "tmp"
        root.mkdir(exist_ok=True)
        return root
    return pathlib.Path(tempfile.gettempdir())


def cli(directory, *args):
    result = subprocess.run(["playwright-cli", f"-s={SESSION}", *args], cwd=directory, env={**os.environ, "TMPDIR": directory}, text=True, capture_output=True)
    if result.returncode != 0 or "### Error" in result.stdout:
        raise AssertionError(result.stdout + result.stderr)
    return result.stdout


class Handler(http.server.SimpleHTTPRequestHandler):
    def log_message(self, *_args):
        pass

    def do_GET(self):
        if self.path.split("?", 1)[0] in ("/sessions", "/s/session-one"):
            self.path = "/index.html"
        super().do_GET()


with tempfile.TemporaryDirectory(prefix="gul-t4-read-", dir=temporary_root()) as directory:
    subprocess.run(["bun", "build", "frontend/browser/read.tsx", "--target", "browser", "--outdir", directory], cwd=ROOT, check=True, capture_output=True)
    pathlib.Path(directory, "index.html").write_text('<!doctype html><html lang="ko"><head><meta charset="UTF-8"><meta name="viewport" content="width=device-width,initial-scale=1,viewport-fit=cover"><link rel="stylesheet" href="/read.css"></head><body style="margin:0"><div id="root"></div><script type="module" src="/read.js"></script></body></html>')
    server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), functools.partial(Handler, directory=directory))
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    url = f"http://127.0.0.1:{server.server_port}"
    try:
        cli(directory, "open", url + "/")
        cli(directory, "snapshot")
        for width, height in ((390, 844), (1440, 900)):
            cli(directory, "run-code", f"async page => {{await page.setViewportSize({{width:{width},height:{height}}});}}")
            cli(directory, "goto", url + "/sessions")
            cli(directory, "run-code", """async page => {
              await page.getByRole('searchbox', {name:'세션 검색'}).fill('한글');
              await page.getByRole('link', {name:/한글 읽기 세션/}).click();
              await page.getByText('검증된 답변', {exact:true}).waitFor();
              await page.getByText('모드 확인 필요', {exact:true}).waitFor();
              if (await page.getByText('첫 메시지에서 선택', {exact:true}).count()) throw Error('Unknown creation mode changed meaning');
              if (await page.getByRole('heading', {name:'한글 읽기 세션', exact:true}).evaluate(node => getComputedStyle(node).fontSize) !== '24px') throw Error('Production CSS overrides read title');
              const timeline = page.locator('#read-timeline');
              if (!await timeline.evaluate(node => node.scrollHeight-node.scrollTop-node.clientHeight < 100)) throw Error('Timeline did not anchor to latest');
              if (await page.evaluate(() => window.readPwned !== undefined) || await timeline.locator('script,img,iframe,object,embed').count()) throw Error('Markdown interpreted active content');
              if (await timeline.locator('a[href^="javascript:"]').count()) throw Error('Unsafe Markdown link');
              await timeline.evaluate(node => {node.scrollTop=0;});
              const old = await timeline.evaluate(node => ({height:node.scrollHeight,top:node.scrollTop}));
              await page.getByRole('button', {name:'이전 메시지', exact:true}).click();
              await page.getByText('메시지 51', {exact:false}).first().waitFor();
              const anchored = await timeline.evaluate(node => ({height:node.scrollHeight,top:node.scrollTop}));
              if (Math.abs(anchored.top-old.top-(anchored.height-old.height))>4) throw Error('Older page changed scroll anchor');
              await timeline.evaluate(node => {node.scrollTop=0;});
              const retained = timeline.locator('[data-cursor="51"]');
              const position = await retained.boundingBox();
              await page.evaluate(() => window.dispatchEvent(new Event('fixture-add-message')));
              await page.getByText('새 이벤트 답변 151', {exact:true}).waitFor();
              if (await retained.count() !== 1) throw Error('Stream update removed displayed history');
              const updated = await retained.boundingBox();
              if (!position || !updated || Math.abs(position.y-updated.y)>4) throw Error('Stream update changed history anchor');
              await page.getByRole('button', {name:'이전 메시지', exact:true}).click();
              await page.evaluate(() => window.dispatchEvent(new Event('fixture-add-message')));
              await page.getByText('새 이벤트 답변 152', {exact:true}).waitFor();
              await timeline.locator('[data-cursor="1"]').waitFor();
              const concurrent = await retained.boundingBox();
              if (!concurrent || Math.abs(position.y-concurrent.y)>4) throw Error('Concurrent older page and delta changed history anchor');
              await page.evaluate(() => window.dispatchEvent(new Event('fixture-seed-activities')));
              await timeline.getByText('echo step-1', {exact:true}).waitFor();
              await timeline.evaluate(node => {
                const target = node.querySelector('[data-cursor="10"]');
                if (target) node.scrollTop += target.getBoundingClientRect().top - node.getBoundingClientRect().top - 24;
              });
              const msg10 = timeline.locator('[data-cursor="10"]');
              const beforeSlide = await msg10.boundingBox();
              await page.evaluate(() => window.dispatchEvent(new Event('fixture-slide-activity')));
              await timeline.getByText('echo step-101', {exact:true}).waitFor();
              if (await timeline.getByText('echo step-1', {exact:true}).count() !== 0) throw Error('Oldest activity was not dropped from 100-item window');
              const afterSlide = await msg10.boundingBox();
              if (!beforeSlide || !afterSlide || Math.abs(beforeSlide.y - afterSlide.y) > 4) throw Error('Activity window update changed reading position');
              if (!await page.getByRole('button', {name:'새 메시지', exact:true}).isVisible()) throw Error('Missing update indicator after activity slide');
              await timeline.evaluate(node => {node.scrollTop=node.scrollHeight;});
              await page.evaluate(() => window.dispatchEvent(new Event('fixture-slide-activity')));
              await timeline.getByText('echo step-102', {exact:true}).waitFor();
              if (!await timeline.evaluate(node => node.scrollHeight-node.scrollTop-node.clientHeight < 100)) throw Error('Timeline did not follow latest activity');
              await page.evaluate(() => window.dispatchEvent(new Event('fixture-clear-activities')));
              if (await page.evaluate(() => document.documentElement.scrollWidth > innerWidth+1)) throw Error('Horizontal page overflow');
              if (await page.getByRole('tab', {name:'대화'}).evaluate(node => node.getBoundingClientRect().height < 44)) throw Error('Touch target below 44px');
            }""")
            cli(directory, "goto", url + "/s/session-one?entry=20")
            cli(directory, "run-code", """async page => {
              await page.getByRole('button', {name:'최신 메시지로'}).click();
              await page.getByText('검증된 답변', {exact:true}).waitFor();
            }""")
        print("T4 read UI passed at 390x844 and 1440x900: paging, anchoring, retained history on stream updates, detached view, production title CSS, Korean navigation, inert Markdown and touch targets")
    finally:
        cli(directory, "close")
        server.shutdown()
        server.server_close()
        thread.join()
