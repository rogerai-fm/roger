<script>
  // Field demo (2026-11-29, founder ask: host the edge demo on the site, under Industrial deployment
  // beside Oil and gas and Wildfire, without having to keep the models running for it to work).
  // The console is a copy of the one that ran live on our lab machine for the oil and gas calls
  // (our internal edge-demo tool), playing a recording of that run: every Pico,
  // Nano, Nano Vision and Giga answer on screen is what the model said at that second, recorded
  // 2026-11-29 by record_replay.py there. Nothing on this page calls a model. On a call, the same
  // console runs live on real hardware; the page sends people to book that (data-lets-talk="demo").
  //
  // Claims: no number on this page beyond what the recording shows. Sensor data is simulated and
  // says so. Camera frames are HPWREN FIgLib frames (UC San Diego), used with permission
  // (founder, 2026-11-29), credited where they show. Where the recording ran on lab hardware
  // standing in for field hardware, the console says which.
  import { siteHead, CSS_SHARED } from "#lib/head.js";
  import Footer from "#lib/ui/Footer.svelte";
  import Nav from "#lib/ui/Nav.svelte";
  import OnAir from "#lib/ui/OnAir.svelte";
  import Rail from "#lib/ui/Rail.svelte";
  const head = siteHead({
    title: 'Field demo: eight well pads at 2 am - RogerAI',
    desc: 'A recorded run of the RogerAI field console: Wave Pico on every sensor, Wave Nano on the gateway, Nano Vision on the pad cameras and Wave Giga answering the superintendent, on eight unattended well pads. Every answer on screen is what the model said. Book a live demo on real hardware.',
    og: { type: 'website', title: 'RogerAI - a night on the field, recorded', desc: 'Eight pads, three cameras, four Wave models. What each model saw, said and passed up, second by second.', url: 'https://rogerai.fm/research-edge-demo.html', image: 'https://rogerai.fm/og-research.png' },
    css: [...CSS_SHARED, 'research.css', 'edge-demo.css'],
    scripts: [{ runtime: true }, { page: "research-edge-demo" }],
  });
  const BOOK = "mailto:labs@rogerai.fm?subject=Live%20demo%20on%20real%20hardware";
</script>
<svelte:head>{@html head}</svelte:head>
  <Rail head='RogerAI &middot; Field demo' rev='Rev. 2026.11 &middot; LABS' />

  <Nav variant='marketing' home='/' promo={false} />

  <main id="top">
    <section class="research-hero">
      <div class="wrap">
        <a class="wf-back mono" href="/research-industry.html">&larr; Industrial deployment</a>
        <span class="hero__eyebrow">
          <OnAir />
          <span class="hero__callsign">FIELD DEMO</span>
        </span>
        <h1>A night on the field, recorded.</h1>
        <p class="research-hero__lead">
          Eight unattended well pads, one gateway, one superintendent asleep at 2 am. A Wave Pico
          reads every sensor. What it is not sure about goes to Wave Nano on the gateway, as text.
          Three pad cameras send their pictures to Nano Vision. Wave Giga, on the field office
          server, answers the questions a person asks.
        </p>
        <p class="research-hero__lead">
          This is a recording of that console running live on our lab machine. Every verdict you
          see is what the model said at that second, and the chat answers are what Wave Giga said
          at the end of each case. Pick a case, then click any node, tile or camera to see exactly
          what it received.
        </p>
        <div class="research-actions research-actions--lead">
          <a class="research-button" data-lets-talk="demo" aria-expanded="false" href={BOOK}>Book a live demo on real hardware</a>
        </div>
      </div>
    </section>

    <section class="section" id="console">
      <div class="wrap">
        <h2>The console</h2>
        <p>Start with a normal night, then play a case: smoke on a camera, a failing compressor, a leak, a stuck sensor.</p>
      </div>
      <div class="tone-zone" data-tone="ink">
        <div class="ed-wide">
          <div class="ed" data-edge-demo data-src="/data/edge-demo-replay.json" data-cams="/assets/edge-demo/cam/">
            <p class="ed-load">Loading the recording. The console needs JavaScript; without it, <a data-lets-talk="demo" aria-expanded="false" href={BOOK}>book a live demo</a> and we will run it for you.</p>
          </div>
          <!-- The camera frames' data credit, in the form the vision module's licence asks for
               (model-cards.json vlCredit). The one place on this page that names the source. -->
          <p class="ed-credit">Data credit. Camera frames: HPWREN archived camera data (CC BY-NC 4.0;
            commercial use under HPWREN&rsquo;s no-fee Commercial Use Permission, registration filed by
            RogerAI). Data courtesy of HPWREN, University of California San Diego. FIgLib: Dewangan et al.
            (2022), Remote Sensing 14(4), 1007. HPWREN data are not intended for decision-making.</p>
        </div>
      </div>
    </section>

    <section class="section" id="real">
      <div class="wrap">
        <h2>What is real here</h2>
        <ul class="ed-facts">
          <li><b>The model answers are real.</b> Wave Pico 293M, Wave Nano 1.45B, Wave Nano-VL and Wave Giga 27B ran on one lab machine while we recorded. The page plays back what they said.</li>
          <li><b>The sensor data is simulated.</b> A simulator writes the readings for eight compressors, healthy and with each fault. The console says so on screen.</li>
          <li><b>The camera frames are real</b>, from public wildfire cameras (the credit is below). They are not oil and gas sites.</li>
          <li><b>The hardware is a stand-in.</b> Lab CPUs and GPUs stand in for the Raspberry Pis, the Jetson Orins and the office server. Each node card says what it ran on.</li>
          <li><b>The procedure is a sample</b> we wrote for this demo. On a site, Giga reads yours.</li>
          <li><b>The models advise; they never operate a unit.</b> Every call is a question for a person.</li>
        </ul>
      </div>
    </section>

    <section class="section research-closing" id="live">
      <div class="wrap">
        <h2>See it live, on real hardware.</h2>
        <p>On a call we run the same console with the models running. You pick the pad and the fault, and you ask Giga your own questions.</p>
        <div class="research-actions research-actions--lead">
          <a class="research-button" data-lets-talk="demo" aria-expanded="false" href={BOOK}>Book a live demo</a>
          <a class="research-button" href="/research-wildfire.html">Wildfire</a>
          <a class="research-button" href="/research-industry.html">Industrial deployment</a>
        </div>
      </div>
    </section>
  </main>

  <Footer anchors='/' />
