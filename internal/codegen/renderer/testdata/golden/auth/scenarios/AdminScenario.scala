package org.example.scenarios

import io.gatling.core.Predef._
import io.gatling.core.structure.{ChainBuilder, ScenarioBuilder}
import org.example.cases._

object AdminScenario {
  def apply(): ScenarioBuilder = new AdminScenario().scn
}

class AdminScenario {

  val chain: ChainBuilder = exec(AdminActions.signed)
    .exec(AdminActions.signedAgain)
    .exec(AdminActions.rsa)
    .exec(AdminActions.ec)
    .exec(AdminActions.typed)
    .exec(AdminActions.reserved)
    .exec(AdminActions.open)

  val scn: ScenarioBuilder = scenario("Admin Scenario")
    .exec(AuthActions.authorize)
    .exec(chain)

}
