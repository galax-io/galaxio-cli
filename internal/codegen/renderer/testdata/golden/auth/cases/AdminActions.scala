package org.example.cases

import io.gatling.http.Predef._
import io.gatling.core.Predef._

object AdminActions {

  val signed = http("GET /admin/signed")
    .get("/admin/signed")
    .header("Authorization", "Bearer #{jwt2}")

  val signedAgain = http("GET /admin/again")
    .get("/admin/again")
    .header("Authorization", "Bearer #{jwt2}")

  val rsa = http("GET /admin/rsa")
    .get("/admin/rsa")
    .queryParam("token", "#{jwt3}")

  val ec = http("GET /admin/ec")
    .get("/admin/ec")
    .header("Authorization", "Bearer #{jwt4}")

  val typed = http("GET /admin/typed")
    .get("/admin/typed")
    .header("Authorization", "Bearer #{type}")

  val reserved = http("GET /admin/reserved")
    .get("/admin/reserved")
    .header("Authorization", "Bearer #{exec}")

  val open = http("GET /admin/open")
    .get("/admin/open")

}
