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
  //
  // Intro (founder's wording, 2026-11-30). The device paragraph describes the demo as the founder
  // runs it live; its last sentence says what the recording below is (the 2026-11-29 lab run, which
  // the console's banner and node table describe in full). Founder's statements, 2026-11-30:
  //  - he has the Raspberry Pi and the Jetson Orins (two) and ran the demo on them together with one
  //    RTX PRO 4500;
  //  - "field deployments" is the wildfire deployment with FireDefense systems;
  //  - Prometheus: the models read Prometheus text (the homepage, the model cards and the Playbox
  //    parser in src/js/wave-patch.js say the same); in the live demo a computer reads the other
  //    pads from it.
  //  The console's labels for pads 3 to 10 (node table, graph, tiles, node card, verdict dialog) were
  //  changed on 2026-11-30 to that layout: one computer reading Prometheus; they said Raspberry Pis.
  //  The recording file is untouched, and what the recording ran on (one lab GPU) still shows.
  import { siteHead, CSS_SHARED } from "#lib/head.js";
  import Footer from "#lib/ui/Footer.svelte";
  import Nav from "#lib/ui/Nav.svelte";
  import OnAir from "#lib/ui/OnAir.svelte";
  import Rail from "#lib/ui/Rail.svelte";
  const head = siteHead({
    title: 'Field demo: eight well pads at 2 am - RogerAI',
    desc: 'A recorded run of the RogerAI field console: Wave Pico on every sensor, Wave Nano on the gateway, Nano Vision on the pad cameras and Wave Giga answering the superintendent, on eight unattended well pads. Every answer on screen is what the model said. Book a live demo on real hardware.',
    og: { type: 'website', title: 'RogerAI - Edge Management, and More', desc: 'Eight pads, three cameras, four Wave models. What each model saw, said and passed up, second by second.', url: 'https://rogerai.fm/research-edge-demo.html', image: 'https://rogerai.fm/og-research.png' },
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
        <h1>Edge Management, and More.</h1>
        <p class="research-hero__lead">
          RogerAI comes with an Edge Management and Monitoring software that understands your
          sensors, adapters, integrations, and even your own or open source models working together
          with our Wave Family of industrial models.
        </p>
        <p class="research-hero__lead">
          We run this demo on real machinery in our lab and our field deployments. In this demo
          there is one Raspberry Pi managing many sensors at once at Pad 07, and a computer reading
          data from Prometheus for the other Pads, all running live on RogerAI&rsquo;s
          <a href="/research-wave-pico.html">Wave Pico</a>. Followed by two Jetson Orin devices, one
          collecting and analysing all the Pads data and another interpreting visual camera feeds
          both running RogerAI&rsquo;s <a href="/research-wave-nano.html">Wave Nano</a>. Lastly a
          device running an RTX PRO 4500 running RogerAI&rsquo;s Wave Giga to interact with the rest
          of the organization. The recording below was made on one lab machine with simulated
          sensor data.
        </p>
        <p class="research-hero__lead">
          This is a live demo that you can book for your site, if interested
          <a data-lets-talk="demo" aria-expanded="false" href={BOOK}>contact us</a>.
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
