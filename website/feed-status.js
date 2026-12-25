// Live feed status for the SHAH site (wave 2.0.0, extended 2.3.0).
// Reads only the public signed feed's metadata: server count, feed age,
// distinct countries (region) and protocols, and how many MLZ-operated
// dedicated servers the feed really carries. The signature itself is
// verified inside the app; this page never claims more than it can see,
// and any failure is shown honestly as "unknown".
(function () {
  var pill = document.getElementById('feed-status-pill');
  var detail = document.getElementById('feed-status-detail');
  if (!pill) return;
  var facts = {
    servers: document.getElementById('feed-fact-servers'),
    countries: document.getElementById('feed-fact-countries'),
    protocols: document.getElementById('feed-fact-protocols'),
    dedicated: document.getElementById('feed-fact-dedicated'),
  };
  var FEED_URL =
    'https://raw.githubusercontent.com/hidooch980/mlz-vpn/main/feeds/feed.v1.json';

  function faNum(n) {
    return String(n).replace(/\d/g, function (d) {
      return '۰۱۲۳۴۵۶۷۸۹'[d];
    });
  }

  function setFact(el, text) {
    if (el) el.textContent = text;
  }

  function setAllFactsUnknown() {
    setFact(facts.servers, 'نامشخص');
    setFact(facts.countries, 'نامشخص');
    setFact(facts.protocols, 'نامشخص');
    setFact(facts.dedicated, 'نامشخص');
  }

  function distinctCount(nodes, key) {
    var seen = {};
    nodes.forEach(function (node) {
      var value = node && node[key];
      if (typeof value === 'string' && value.trim() !== '') {
        seen[value.trim().toLowerCase()] = true;
      }
    });
    return Object.keys(seen).length;
  }

  function ageText(ageMin) {
    if (ageMin < 120) return 'حدود ' + faNum(ageMin) + ' دقیقه پیش';
    var hours = Math.round(ageMin / 60);
    if (hours < 48) return 'حدود ' + faNum(hours) + ' ساعت پیش';
    return 'حدود ' + faNum(Math.round(hours / 24)) + ' روز پیش';
  }

  fetch(FEED_URL, { cache: 'no-store' })
    .then(function (res) {
      if (!res.ok) throw new Error('http ' + res.status);
      return res.json();
    })
    .then(function (feed) {
      var nodes = Array.isArray(feed.nodes) ? feed.nodes : [];
      var generated = feed.generated_at ? new Date(feed.generated_at) : null;
      var ageMin =
        generated && !isNaN(generated)
          ? Math.max(0, Math.round((Date.now() - generated.getTime()) / 60000))
          : null;
      var countries = distinctCount(nodes, 'region');
      var protocols = distinctCount(nodes, 'protocol');
      var dedicated = nodes.filter(function (node) {
        return node && node.dedicated === true;
      }).length;

      setFact(facts.servers, faNum(nodes.length) + ' سرور');
      setFact(
        facts.countries,
        countries > 0 ? faNum(countries) + ' کشور' : 'نامشخص'
      );
      setFact(
        facts.protocols,
        protocols > 0 ? faNum(protocols) + ' پروتکل' : 'نامشخص'
      );
      setFact(
        facts.dedicated,
        dedicated > 0
          ? faNum(dedicated) + ' سرور اختصاصی SHAH'
          : 'هنوز سرور اختصاصی زنده نیست'
      );

      if (nodes.length === 0) {
        pill.textContent = 'فید خالی است';
        detail.textContent =
          'فایل فید خوانده شد اما سروری در آن نیست؛ برنامه مسیرهای اضطراری را امتحان می‌کند. سرور اختصاصی SHAH هنوز زنده نیست.';
        return;
      }
      pill.textContent =
        'فید فعال است • ' + faNum(nodes.length) + ' سرور';
      var parts = [];
      parts.push(
        ageMin === null
          ? 'زمان تولید فید نامشخص است.'
          : 'آخرین به‌روزرسانی فید ' + ageText(ageMin) + ' بوده است.'
      );
      var ttl = typeof feed.ttl_seconds === 'number' ? feed.ttl_seconds : null;
      if (ageMin !== null && ttl !== null && ageMin * 60 > ttl) {
        parts.push(
          'این فید از مهلت اعتبارش گذشته است؛ برنامه سرورها را دوباره تست می‌کند و در صورت نیاز مسیرهای اضطراری را امتحان می‌کند.'
        );
      }
      if (countries > 0) {
        parts.push('سرورها در ' + faNum(countries) + ' کشور پخش‌اند.');
      }
      if (protocols > 0) {
        parts.push(faNum(protocols) + ' پروتکل در فید هست.');
      }
      parts.push(
        dedicated > 0
          ? faNum(dedicated) + ' سرور اختصاصی SHAH در فید هست.'
          : 'سرور اختصاصی SHAH هنوز زنده نیست؛ همهٔ سرورهای فید عمومی‌اند.'
      );
      parts.push('امضای فید داخل برنامه بررسی می‌شود.');
      detail.textContent = parts.join(' ');
    })
    .catch(function () {
      pill.textContent = 'وضعیت فید نامشخص است';
      setAllFactsUnknown();
      detail.textContent =
        'خواندن فایل فید از این مرورگر ممکن نشد (ممکن است شبکه یا فیلترینگ باشد)؛ این به‌معنای قطعی سرورها نیست.';
    });
})();
