export namespace backend {
	
	export class GPAEntry {
	    student_id: number;
	    student_name: string;
	    gpa?: number;
	    total_credits?: number;
	
	    static createFrom(source: any = {}) {
	        return new GPAEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.student_id = source["student_id"];
	        this.student_name = source["student_name"];
	        this.gpa = source["gpa"];
	        this.total_credits = source["total_credits"];
	    }
	}
	export class Session {
	    user_id: number;
	    role: string;
	    name: string;
	
	    static createFrom(source: any = {}) {
	        return new Session(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.user_id = source["user_id"];
	        this.role = source["role"];
	        this.name = source["name"];
	    }
	}
	export class LoginResp {
	    token: string;
	    sess: Session;
	
	    static createFrom(source: any = {}) {
	        return new LoginResp(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.token = source["token"];
	        this.sess = this.convertValues(source["sess"], Session);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class PayResult {
	    payment_id: number;
	    bill_id: number;
	    student_id: number;
	    amount: number;
	    status: string;
	    at: string;
	
	    static createFrom(source: any = {}) {
	        return new PayResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.payment_id = source["payment_id"];
	        this.bill_id = source["bill_id"];
	        this.student_id = source["student_id"];
	        this.amount = source["amount"];
	        this.status = source["status"];
	        this.at = source["at"];
	    }
	}
	export class ScheduleRow {
	    student_id: number;
	    student_name: string;
	    section_id: number;
	    course_id: string;
	    course_name: string;
	    term_code: string;
	    weekday: number;
	    start_time: string;
	    end_time: string;
	    room: string;
	    teacher: string;
	    status: string;
	
	    static createFrom(source: any = {}) {
	        return new ScheduleRow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.student_id = source["student_id"];
	        this.student_name = source["student_name"];
	        this.section_id = source["section_id"];
	        this.course_id = source["course_id"];
	        this.course_name = source["course_name"];
	        this.term_code = source["term_code"];
	        this.weekday = source["weekday"];
	        this.start_time = source["start_time"];
	        this.end_time = source["end_time"];
	        this.room = source["room"];
	        this.teacher = source["teacher"];
	        this.status = source["status"];
	    }
	}
	
	export class Student {
	    id: number;
	    name: string;
	    dept: string;
	    score: number;
	
	    static createFrom(source: any = {}) {
	        return new Student(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.dept = source["dept"];
	        this.score = source["score"];
	    }
	}
	export class TranscriptRow {
	    student_id: number;
	    student_name: string;
	    dept_code: string;
	    course_id: string;
	    course_name: string;
	    credit: number;
	    score: number;
	    grade_point?: number;
	    quality_points?: number;
	    graded_at?: string;
	
	    static createFrom(source: any = {}) {
	        return new TranscriptRow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.student_id = source["student_id"];
	        this.student_name = source["student_name"];
	        this.dept_code = source["dept_code"];
	        this.course_id = source["course_id"];
	        this.course_name = source["course_name"];
	        this.credit = source["credit"];
	        this.score = source["score"];
	        this.grade_point = source["grade_point"];
	        this.quality_points = source["quality_points"];
	        this.graded_at = source["graded_at"];
	    }
	}
	export class TuitionRow {
	    bill_id: number;
	    student_id: number;
	    term_code: string;
	    amount_due: number;
	    paid: number;
	    scholarship: number;
	    balance: number;
	    generated_at: string;
	
	    static createFrom(source: any = {}) {
	        return new TuitionRow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.bill_id = source["bill_id"];
	        this.student_id = source["student_id"];
	        this.term_code = source["term_code"];
	        this.amount_due = source["amount_due"];
	        this.paid = source["paid"];
	        this.scholarship = source["scholarship"];
	        this.balance = source["balance"];
	        this.generated_at = source["generated_at"];
	    }
	}

}

