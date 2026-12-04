// Waits up to 30 s for the app's media session to play, as after a media
// button, and records whether it did in output.appPlaying. Android only.
output.appPlaying = false;
for (let i = 0; i < 6 && !output.appPlaying; i++) {
  const response = http.get(CONTROL + "/app/playing?ms=5000");
  if (response.status !== 200) {
    throw new Error("the harness could not check the app: " + response.status);
  }
  output.appPlaying = json(response.body).playing;
}
