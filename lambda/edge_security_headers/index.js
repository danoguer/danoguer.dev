const headers = {
  "strict-transport-security": {
    key: "Strict-Transport-Security",
    value: "max-age=31536000",
  },
  "content-security-policy": {
    key: "Content-Security-Policy",
    // Inline scripts, event handlers, and styles still exist in the static pages.
    value: [
      "default-src 'self'",
      "base-uri 'self'",
      "object-src 'none'",
      "frame-ancestors 'none'",
      "form-action 'self'",
      "script-src 'self' 'unsafe-inline' https://cdn.credly.com",
      "style-src 'self' 'unsafe-inline' https://fonts.googleapis.com",
      "font-src 'self' https://fonts.gstatic.com",
      "img-src 'self' data:",
      "connect-src 'self' https://ewifkwwcdg6vpunx2rn5hrojti0napqh.lambda-url.eu-west-1.on.aws https://*.credly.com",
      "frame-src 'self' https://www.credly.com",
      "upgrade-insecure-requests",
    ].join("; "),
  },
  "x-content-type-options": {
    key: "X-Content-Type-Options",
    value: "nosniff",
  },
  "x-frame-options": {
    key: "X-Frame-Options",
    value: "DENY",
  },
  "referrer-policy": {
    key: "Referrer-Policy",
    value: "strict-origin-when-cross-origin",
  },
  "permissions-policy": {
    key: "Permissions-Policy",
    value: "camera=(), microphone=(), geolocation=()",
  },
};

exports.handler = async (event) => {
  const response = event.Records?.[0]?.cf?.response;
  if (!response) {
    throw new Error("CloudFront response is missing from the Lambda@Edge event");
  }

  response.headers ??= {};
  for (const [name, header] of Object.entries(headers)) {
    response.headers[name] = [header];
  }
  return response;
};
