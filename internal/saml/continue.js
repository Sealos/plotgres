// The page that receives the form of the provider. It gives the answer to the web app, whose
// requests are those of Plotgres itself: only they have its cookies.
{
  const { response, state } = document.forms.answer.elements;
  // Where Plotgres is, if that is not the root of the host. The key is that of web/src/address.ts.
  const { path = "" } = document.documentElement.dataset;
  try {
    sessionStorage.setItem(path === "" ? "plotgres.saml" : `plotgres:${path}:saml`, JSON.stringify({ response: response.value, state: state.value }));
  } catch {
    // Storage is blocked. The next page says that the sign-in did not work.
  }
  location.replace(`${path}/sign-in/saml/callback`);
}
