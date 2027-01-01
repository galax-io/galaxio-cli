package org.example.scenarios

import io.gatling.core.Predef._
import io.gatling.core.structure.ScenarioBuilder
import org.example.cases._

object AllScenario {
  def apply(): ScenarioBuilder = new AllScenario().scn
}

class AllScenario {

  val scn: ScenarioBuilder = scenario("All Scenario")
    .exec(AuthActions.authorize)
    .exec(new OrdersScenario().chain)
    .exec(new AdminScenario().chain)

}
