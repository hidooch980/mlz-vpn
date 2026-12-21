// Live feed status for the MLZ VPN site (wave 2.0.0).
// Reads only the public signed feed's metadata. The signature itself is
// verified inside the app; this page never claims more than it can see,
// and any failure is shown honestly as "unknown".
(function () {
  var pill = document.getElementById('feed-status-pill');
  var detail = document.getElementById('feed-status-detail');
  if (!pill) return;
  var FEED_URL =
    'https://raw.githubusercontent.com/hidooch980/mlz-vpn/main/feeds/feed.v1.json';

  function faNum(n) {
    return String(n).replace(/\d/g, function (d) {
      return '۰۱۲۳۴۵۶۷۸۹'[d];
    });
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
      if (nodes.length === 0) {
        pill.textContent = 'فید خالی است';
        detail.textContent =
          'فایل فید خوانده شد اما سروری در آن نیست؛ برنامه مسیرهای اضطراری را امتحان می‌کند.';
        return;
      }
      pill.textContent =
        'فید فعال است • ' + faNum(nodes.length) + ' سرور';
      detail.textContent =
        ageMin === null
          ? 'زمان تولید فید نامشخص است.'
          : 'آخرین به‌روزرسانی فید حدود ' +
            faNum(ageMin) +
            ' دقیقه پیش بوده است. امضای فید داخل برنامه بررسی می‌شود.';
    })
    .catch(function () {
      pill.textContent = 'وضعیت فید نامشخص است';
      detail.textContent =
        'خواندن فایل فید از این مرورگر ممکن نشد (ممکن است شبکه یا فیلترینگ باشد)؛ این به‌معنای قطعی سرورها نیست.';
    });
})();
