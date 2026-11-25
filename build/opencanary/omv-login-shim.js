// The nas persona's one addition to OpenMediaVault's login page (#141,
// owner decision 92b). OMV's page sends a login as JSON to /rpc.php
// (service Session, method login), which OpenCanary does not log. This
// passes the same attempt on to /index.html as a form POST, username and
// password, which is what OpenCanary records as an http login attempt, and
// then lets the page's own request carry on to /rpc.php, whose answer is
// OMV's own failed-login response (the server side serves it; this file
// says nothing of it).
(function () {
  var open = XMLHttpRequest.prototype.open;
  var send = XMLHttpRequest.prototype.send;
  XMLHttpRequest.prototype.open = function (method, url) {
    this.__omvRpc = /(^|\/)rpc\.php(\?|$)/.test(String(url));
    return open.apply(this, arguments);
  };
  XMLHttpRequest.prototype.send = function (body) {
    if (this.__omvRpc && typeof body === "string") {
      try {
        var call = JSON.parse(body);
        if (call && call.service === "Session" && call.method === "login" && call.params) {
          var form = new URLSearchParams();
          form.set("username", String(call.params.username));
          form.set("password", String(call.params.password));
          fetch("/index.html", {
            method: "POST",
            headers: { "Content-Type": "application/x-www-form-urlencoded" },
            body: form.toString(),
            credentials: "same-origin",
            keepalive: true
          }).catch(function () {});
        }
      } catch (e) { /* not JSON: nothing to pass on */ }
    }
    return send.apply(this, arguments);
  };
})();
