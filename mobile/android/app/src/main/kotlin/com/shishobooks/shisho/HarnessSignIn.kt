package com.shishobooks.shisho

/**
 * The account a debug build signs in to as it launches, when the Maestro
 * harness names one in the launch's extras, so a flow that isn't about
 * signing in skips typing on the sign-in screen
 * (`subflows/launch_signed_in.yaml` in the harness's flows). It signs in
 * through the same path as the screen. Release builds have none
 * (`harnessSignIn` in each build type).
 */
data class HarnessSignIn(val server: String, val username: String, val password: String)
