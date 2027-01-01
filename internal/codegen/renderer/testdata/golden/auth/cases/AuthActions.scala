package org.example.cases

import io.gatling.core.Predef._
import org.galaxio.gatling.config.SimulationConfig.getStringParam
import org.galaxio.gatling.utils.jwt._

object AuthActions {

  private val token         = getStringParam("token")
  private val accessToken   = getStringParam("accessToken")
  private val basicUsername = getStringParam("basicUsername")
  private val basicPassword = getStringParam("basicPassword")
  private val jwtValue      = getStringParam("jwt")
  private val apiKey        = getStringParam("apiKey")
  private val userId        = getStringParam("userId")
  private val typeValue     = getStringParam("type")
  private val execValue     = getStringParam("exec")
  private val jwt2Token     = jwt("HS256", getStringParam("exec")).defaultHeader
    .payload("{\"sub\": \"#{userId}\"}")
  private val jwt3Token     = jwt("RS256", JwtKeys.rsaPrivateKeyFromFile(getStringParam("jwtPrivateKeyFile")))
    .header("{\"alg\":\"RS256\",\"kid\":\"one\"}")
    .payload("{\"sub\": \"1\"}")
  private val jwt4Token     = jwt("ES256", JwtKeys.ecPrivateKeyFromFile(getStringParam("jwtPrivateKeyFile"))).defaultHeader
    .payload("{}")

  // Put your own way of getting a token here.
  val authorize = exec(
    _.setAll(
      "token"         -> token,
      "accessToken"   -> accessToken,
      "basicUsername" -> basicUsername,
      "basicPassword" -> basicPassword,
      "jwt"           -> jwtValue,
      "apiKey"        -> apiKey,
      "userId"        -> userId,
      "type"          -> typeValue,
      "exec"          -> execValue,
    ),
  ).exec(_.setJwt(jwt2Token, "jwt2")).exec(_.setJwt(jwt3Token, "jwt3")).exec(_.setJwt(jwt4Token, "jwt4"))

}
