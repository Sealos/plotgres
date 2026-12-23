// The page that receives the form of the provider. It gives the answer to the web app, whose
// requests are those of Plotgres itself: only they have its cookies.
{
  const { response, state } = document.forms.answer.elements;
  try {
    sessionStorage.setItem("plotgres.saml", JSON.stringify({ response: response.value, state: state.value }));
  } catch {
    // Storage is blocked. The next page says that the sign-in did not work.
  }
  location.replace("/sign-in/saml/callback");
}
