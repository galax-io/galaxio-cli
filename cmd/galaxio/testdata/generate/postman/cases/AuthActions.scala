package com.example.perf.cases

import io.gatling.core.Predef._
import org.galaxio.gatling.config.SimulationConfig.getStringParam

object AuthActions {

  private val apiKey      = getStringParam("apiKey")
  private val accessToken = getStringParam("accessToken")

  // Put your own way of getting a token here.
  val authorize = exec(
    _.setAll(
      "apiKey"      -> apiKey,
      "accessToken" -> accessToken,
    ),
  )

}
