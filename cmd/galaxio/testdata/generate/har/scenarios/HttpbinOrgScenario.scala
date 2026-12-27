package com.example.perf.scenarios

import io.gatling.core.Predef._
import io.gatling.core.structure.ScenarioBuilder
import com.example.perf.cases._

object HttpbinOrgScenario {
  def apply(): ScenarioBuilder = new HttpbinOrgScenario().scn
}

class HttpbinOrgScenario {

  val scn: ScenarioBuilder = scenario("HttpbinOrg Scenario")
    .exec(HttpbinOrgActions.getGet)

}
