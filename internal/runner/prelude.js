// Runs before every script. Receives the host object built in script.go and
// defines the Postman-compatible globals on top of it. Returns a function
// reporting the request as the script left it.
(function (host) {
  'use strict';

  function text(value) {
    if (typeof value === 'string') return value;
    if (value instanceof Error) return String(value);
    if (value !== null && typeof value === 'object') {
      try { return JSON.stringify(value); } catch (e) { return String(value); }
    }
    return String(value);
  }

  function scope(api) {
    return {
      name: host.envName,
      get: function (key) { return api.get(String(key)); },
      has: function (key) { return api.get(String(key)) !== undefined; },
      set: function (key, value) { api.set(String(key), text(value)); },
      unset: function (key) { api.unset(String(key)); },
      replaceIn: function (value) { return host.replaceIn(String(value)); },
      toObject: function () { return JSON.parse(host.variables()); }
    };
  }

  // headers is a list of {key, value}; names are case-insensitive.
  function headerList(headers) {
    function same(name) {
      return function (h) { return h.key.toLowerCase() === String(name).toLowerCase(); };
    }
    function entry(header, value) {
      if (typeof header === 'string') return { key: header, value: text(value) };
      return { key: String(header.key), value: text(header.value) };
    }
    return {
      get: function (name) { var h = headers.filter(same(name))[0]; return h && h.value; },
      has: function (name) { return headers.some(same(name)); },
      add: function (header, value) { headers.push(entry(header, value)); },
      upsert: function (header, value) {
        var h = entry(header, value);
        this.remove(h.key);
        headers.push(h);
      },
      remove: function (name) {
        for (var i = headers.length - 1; i >= 0; i--) if (same(name)(headers[i])) headers.splice(i, 1);
      },
      each: function (fn) { headers.forEach(fn); },
      all: function () { return headers.slice(); },
      toObject: function () {
        var out = {};
        headers.forEach(function (h) { out[h.key] = h.value; });
        return out;
      }
    };
  }

  function equal(a, b) {
    if (Object.is(a, b)) return true;
    if (a === null || b === null || typeof a !== 'object' || typeof b !== 'object') return false;
    if (Array.isArray(a) !== Array.isArray(b)) return false;
    if (a instanceof Date || b instanceof Date) return a instanceof Date && b instanceof Date && a.getTime() === b.getTime();
    var keys = Object.keys(a);
    return keys.length === Object.keys(b).length && keys.every(function (k) {
      return Object.prototype.hasOwnProperty.call(b, k) && equal(a[k], b[k]);
    });
  }

  function typeName(value) {
    if (value === null) return 'null';
    if (Array.isArray(value)) return 'array';
    if (value instanceof Date) return 'date';
    if (value instanceof RegExp) return 'regexp';
    return typeof value;
  }

  function contains(haystack, needle) {
    if (typeof haystack === 'string') return haystack.indexOf(text(needle)) >= 0;
    if (Array.isArray(haystack)) return haystack.some(function (item) { return equal(item, needle); });
    if (haystack !== null && typeof haystack === 'object') {
      return Object.keys(needle).every(function (k) { return equal(haystack[k], needle[k]); });
    }
    return false;
  }

  function show(value) {
    var s = typeof value === 'string' ? JSON.stringify(value) : value === undefined ? 'undefined' : text(value);
    return s.length > 200 ? s.slice(0, 200) + '...' : s;
  }

  function fail(message) {
    var e = new Error(message);
    e.name = 'AssertionError';
    throw e;
  }

  // The part of chai's expect() that API tests use.
  function expect(value, message, negated) {
    var chain = {};
    function check(ok, expectation) {
      if (ok === !!negated) {
        fail((message ? message + ': ' : '') + 'expected ' + show(value) + (negated ? ' not ' : ' ') + expectation);
      }
      return chain;
    }
    ['to', 'be', 'been', 'is', 'that', 'which', 'and', 'has', 'have', 'with', 'at', 'of', 'same', 'deep', 'nested', 'does'].forEach(function (word) {
      Object.defineProperty(chain, word, { get: function () { return chain; } });
    });
    Object.defineProperty(chain, 'not', { get: function () { return expect(value, message, !negated); } });

    function property(name, test, expectation) {
      Object.defineProperty(chain, name, { get: function () { return check(test(), expectation); } });
    }
    property('ok', function () { return !!value; }, 'to be truthy');
    property('true', function () { return value === true; }, 'to be true');
    property('false', function () { return value === false; }, 'to be false');
    property('null', function () { return value === null; }, 'to be null');
    property('undefined', function () { return value === undefined; }, 'to be undefined');
    property('NaN', function () { return value !== value; }, 'to be NaN');
    property('exist', function () { return value !== null && value !== undefined; }, 'to exist');
    property('empty', function () {
      if (value === null || value === undefined) return false;
      return (typeof value === 'string' || Array.isArray(value) ? value : Object.keys(value)).length === 0;
    }, 'to be empty');

    function method(names, test, expectation) {
      names.forEach(function (name) {
        chain[name] = function (arg, arg2) { return check(test(arg, arg2), expectation(arg, arg2)); };
      });
    }
    method(['a', 'an'], function (type) { return typeName(value) === String(type).toLowerCase(); }, function (type) { return 'to be a ' + type; });
    method(['equal', 'equals', 'eq'], function (other) { return value === other; }, function (other) { return 'to equal ' + show(other); });
    method(['eql', 'eqls'], function (other) { return equal(value, other); }, function (other) { return 'to deeply equal ' + show(other); });
    method(['include', 'includes', 'contain', 'contains', 'string'], function (other) { return contains(value, other); }, function (other) { return 'to include ' + show(other); });
    method(['above', 'gt', 'greaterThan'], function (n) { return value > n; }, function (n) { return 'to be above ' + n; });
    method(['below', 'lt', 'lessThan'], function (n) { return value < n; }, function (n) { return 'to be below ' + n; });
    method(['least', 'gte'], function (n) { return value >= n; }, function (n) { return 'to be at least ' + n; });
    method(['most', 'lte'], function (n) { return value <= n; }, function (n) { return 'to be at most ' + n; });
    method(['within'], function (lo, hi) { return value >= lo && value <= hi; }, function (lo, hi) { return 'to be within ' + lo + '..' + hi; });
    method(['match'], function (re) { return re.test(value); }, function (re) { return 'to match ' + re; });
    method(['oneOf'], function (list) { return list.some(function (item) { return equal(item, value); }); }, function (list) { return 'to be one of ' + show(list); });
    method(['lengthOf', 'length'], function (n) { return value !== null && value !== undefined && value.length === n; }, function (n) { return 'to have length ' + n; });
    method(['keys', 'key'], function (keys) {
      return [].concat(keys).every(function (k) { return value !== null && typeof value === 'object' && k in value; });
    }, function (keys) { return 'to have keys ' + show(keys); });
    chain.property = function (name, expected) {
      var found = value !== null && value !== undefined && name in Object(value);
      if (arguments.length > 1) {
        check(found && equal(value[name], expected), 'to have property ' + show(name) + ' of ' + show(expected));
      } else {
        check(found, 'to have property ' + show(name));
      }
      return found ? expect(value[name], message) : chain;
    };
    return chain;
  }

  function responseAssertions(response, negated) {
    function check(ok, expectation) {
      if (ok === !!negated) fail('expected response ' + (negated ? 'not ' : '') + expectation);
    }
    var have = {
      status: function (want) {
        check(want === response.code || want === response.status, 'to have status ' + want + ' but got ' + response.code);
      },
      header: function (name, value) {
        var ok = response.headers.has(name) && (arguments.length < 2 || response.headers.get(name) === value);
        check(ok, 'to have header ' + name + (arguments.length < 2 ? '' : ': ' + value));
      },
      body: function (want) {
        check(arguments.length ? response.text() === want : response.text() !== '', 'to have ' + (arguments.length ? 'the given body' : 'a body'));
      },
      jsonBody: function (name) {
        var body;
        try { body = response.json(); } catch (e) { check(false, 'to have a JSON body'); return; }
        check(arguments.length === 0 || (body !== null && typeof body === 'object' && name in body), 'to have a JSON body' + (arguments.length ? ' with ' + name : ''));
      }
    };
    var be = {};
    function range(name, lo, hi) {
      Object.defineProperty(be, name, { get: function () { check(response.code >= lo && response.code <= hi, 'to be ' + name + ' but got ' + response.code); return true; } });
    }
    range('ok', 200, 299); range('success', 200, 299); range('redirection', 300, 399);
    range('clientError', 400, 499); range('serverError', 500, 599); range('error', 400, 599);
    range('unauthorized', 401, 401); range('forbidden', 403, 403); range('notFound', 404, 404); range('badRequest', 400, 400);
    Object.defineProperty(be, 'json', { get: function () { have.jsonBody(); return true; } });
    var to = { have: have, be: be };
    Object.defineProperty(to, 'not', { get: function () { return responseAssertions(response, !negated); } });
    return to;
  }

  function unsupported(name) {
    return function () { throw new Error(name + ' is not supported'); };
  }

  function log() {
    host.log(Array.prototype.map.call(arguments, text).join(' '));
  }

  var request = JSON.parse(host.request);
  var requestHeaders = request.headers;
  var body = {
    mode: 'raw',
    raw: request.body,
    update: function (value) { this.raw = typeof value === 'string' ? value : value && value.raw !== undefined ? value.raw : text(value); },
    toString: function () { return this.raw; }
  };

  var environment = scope(host.environment);
  var pm = {
    info: { requestName: host.name, eventName: host.response ? 'test' : 'prerequest' },
    environment: environment,
    globals: environment,
    collectionVariables: environment,
    variables: scope(host.locals),
    request: {
      method: request.method,
      url: request.url,
      headers: headerList(requestHeaders),
      body: body
    },
    test: function (name, fn) {
      try {
        fn();
        host.test(String(name), '');
      } catch (e) {
        host.test(String(name), (e && e.message) || String(e) || 'failed');
      }
    },
    expect: function (value, message) { return expect(value, message); },
    sendRequest: unsupported('pm.sendRequest'),
    execution: { setNextRequest: unsupported('pm.execution.setNextRequest'), skipRequest: unsupported('pm.execution.skipRequest') }
  };

  if (host.response) {
    var meta = JSON.parse(host.response);
    var response = {
      code: meta.code,
      status: meta.status,
      responseTime: meta.time,
      responseSize: meta.size,
      headers: headerList(meta.headers),
      text: function () { return host.responseText(); },
      json: function () { return JSON.parse(host.responseText()); }
    };
    response.to = responseAssertions(response);
    pm.response = response;
    // The pre-pm API, still common in older collections.
    globalThis.responseBody = host.responseText();
    globalThis.responseCode = { code: response.code, name: response.status };
    globalThis.responseTime = response.responseTime;
  }

  globalThis.pm = pm;
  globalThis.console = { log: log, info: log, warn: log, error: log, debug: log };
  globalThis.btoa = function (s) { return host.btoa(String(s)); };
  globalThis.atob = function (s) { return host.atob(String(s)); };
  globalThis.tests = {};
  globalThis.postman = {
    setEnvironmentVariable: environment.set, getEnvironmentVariable: environment.get, clearEnvironmentVariable: environment.unset,
    setGlobalVariable: environment.set, getGlobalVariable: environment.get, clearGlobalVariable: environment.unset,
    setNextRequest: unsupported('postman.setNextRequest')
  };

  return function () {
    Object.keys(globalThis.tests).forEach(function (name) {
      host.test(name, globalThis.tests[name] ? '' : 'failed');
    });
    var b = pm.request.body;
    return JSON.stringify({
      method: String(pm.request.method),
      url: String(pm.request.url),
      headers: requestHeaders,
      body: b === null || b === undefined ? '' : typeof b === 'object' && 'raw' in b ? text(b.raw) : text(b)
    });
  };
})
